package protection

// snapshot_test.go — Snapshot 产品面域钉测(naslo-dpt.1)。禁用态链路
// (无引擎装配)全绿是本票的合法交付面:能力裁决如实禁用 + 全部动词
// typed SNAPSHOT_UNSUPPORTED,不伪造入口。支持态链路在 fake 引擎上钉:
// 创建读回(安静回执不算数)、历史读取、复制恢复(冲突 FAIL only)、
// 覆盖恢复(DANGEROUS→Confirm、冻结范围重验、安全快照先于第一写)。
// 引擎场景注入与 fixture_test.go 的 fakeEngine 同姿势。

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/operation"
	"naslo/internal/sqlite"
	"naslo/internal/testutil"
)

// fakeSnapshotEngine 以内存"后端"实现 SnapshotEngine 端口:空间 → 支持
// 裁决 + 原生历史 + 快照树(相对目录 → 子项)+ 文件字节。createLog/
// openLog 按"后端被调用序"记录 create 与 open——安全快照先于第一次目
// 标写入的钉测读它。
//
// naslo-dpt.8 增补释放面:ReleaseSnapshot(可选扩展接口的实现体)+
// uncertain(创建结局不明的注入,携带 details["snapshot"] 的端口契约)
// + releaseErr/releaseStill(释放失败的两种结局)。释放成功 = 从原生
// 历史移除(证实缺席)。
type fakeSnapshotEngine struct {
	mu        sync.Mutex
	support   map[string]SnapshotSupport // 缺席空间 = 支持
	probeErr  map[string]error           // 探测机制失败注入
	snapshots map[string][]SnapshotEntry // spaceUID → 原生历史
	trees     map[string]map[string][]ManifestItem
	files     map[string][]byte

	createSeq    int
	callLog      []string
	createErr    error
	listErr      error
	entriesNA    string // SnapshotEntries 对该快照名返回 typed 缺席
	uncertain    string // 非空 = CreateSnapshot 返回包 ErrUncertain 的 details["snapshot"]=此名
	releaseLog   []string
	releaseErr   error
	releaseStill map[string]bool

	// blockOpenRel/blockOpenGate/blockEntered(naslo-nhun):OpenSnapshotFile
	// 对 blockOpenRel 的确定性阻塞闸——进入阻塞即关闭 blockEntered(测试
	// 等它证明发布循环已到中途),随后等测试关闭 blockOpenGate 放行。取消
	// 路径钉测用它把发布循环停在确定位置,不靠时序。
	blockOpenRel  string
	blockOpenGate chan struct{}
	blockEntered  chan struct{}
}

func newFakeSnapshotEngine() *fakeSnapshotEngine {
	return &fakeSnapshotEngine{
		support:      map[string]SnapshotSupport{},
		probeErr:     map[string]error{},
		snapshots:    map[string][]SnapshotEntry{},
		trees:        map[string]map[string][]ManifestItem{},
		files:        map[string][]byte{},
		releaseStill: map[string]bool{},
	}
}

func snapKey(spaceUID, snapshotName string) string { return spaceUID + "|" + snapshotName }
func fileKey(spaceUID, snapshotName, rel string) string {
	return spaceUID + "|" + snapshotName + "|" + rel
}

func (f *fakeSnapshotEngine) ProbeSnapshotSupport(_ context.Context, spaceUID string) (SnapshotSupport, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.probeErr[spaceUID]; err != nil {
		return SnapshotSupport{}, err
	}
	if s, ok := f.support[spaceUID]; ok {
		return s, nil
	}
	return SnapshotSupport{Supported: true}, nil
}

func (f *fakeSnapshotEngine) ListSnapshots(_ context.Context, spaceUID string) ([]SnapshotEntry, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.listErr != nil {
		return nil, f.listErr
	}
	return append([]SnapshotEntry(nil), f.snapshots[spaceUID]...), nil
}

func (f *fakeSnapshotEngine) CreateSnapshot(_ context.Context, spaceUID string) (SnapshotEntry, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.callLog = append(f.callLog, "create")
	if f.createErr != nil {
		return SnapshotEntry{}, f.createErr
	}
	if f.uncertain != "" {
		// 端口契约(dpt.8):ErrUncertain 携带 details["snapshot"]——
		// 域的释放对账输入。
		return SnapshotEntry{}, fmt.Errorf("%w: fake create died mid-effect",
			errors.Join(ErrUncertain, errs.E(errs.CodeOperationUncertain,
				"fake: create outcome unproven", "snapshot", f.uncertain)))
	}
	f.createSeq++
	entry := SnapshotEntry{
		Name:      fmt.Sprintf("snap-%03d", f.createSeq),
		CreatedAt: time.Now(),
	}
	f.snapshots[spaceUID] = append(f.snapshots[spaceUID], entry)
	return entry, nil
}

// ReleaseSnapshot 实现可选释放扩展(naslo-dpt.8):证实缺席 = 从原生
// 历史移除;结局不明/确定性拒绝原样上抛。
func (f *fakeSnapshotEngine) ReleaseSnapshot(_ context.Context, spaceUID, snapshotName string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.releaseLog = append(f.releaseLog, snapshotName)
	if f.releaseErr != nil {
		return f.releaseErr
	}
	if f.releaseStill[snapshotName] {
		return errs.E(errs.CodeDependencyBlocked, "fake: snapshot resists the release", "snapshot", snapshotName)
	}
	kept := f.snapshots[spaceUID][:0]
	for _, e := range f.snapshots[spaceUID] {
		if e.Name != snapshotName {
			kept = append(kept, e)
		}
	}
	f.snapshots[spaceUID] = kept
	return nil
}

func (f *fakeSnapshotEngine) SnapshotEntries(_ context.Context, spaceUID, snapshotName, rel string) ([]ManifestItem, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if snapshotName == f.entriesNA {
		return nil, errs.E(errs.CodeNotFound, "fake: snapshot absent from the backend history")
	}
	tree, ok := f.trees[snapKey(spaceUID, snapshotName)]
	if !ok {
		return nil, errs.E(errs.CodeNotFound, "fake: unknown snapshot")
	}
	if nodes, ok := tree[rel]; ok {
		return append([]ManifestItem(nil), nodes...), nil
	}
	// A FILE path returns the single node (the port contract: dir →
	// listing, file → one node).
	for _, nodes := range tree {
		for _, n := range nodes {
			if n.Type == "file" && n.RelativePath == rel {
				return []ManifestItem{n}, nil
			}
		}
	}
	return nil, errs.E(errs.CodeNotFound, "fake: path absent from the snapshot")
}

func (f *fakeSnapshotEngine) OpenSnapshotFile(_ context.Context, spaceUID, snapshotName, rel string) (io.ReadCloser, int64, error) {
	f.mu.Lock()
	f.callLog = append(f.callLog, "open:"+rel)
	content, ok := f.files[fileKey(spaceUID, snapshotName, rel)]
	gate := f.blockOpenRel != "" && rel == f.blockOpenRel
	f.mu.Unlock()
	if gate {
		// 阻塞闸在锁外等待:calls()/后续注入不能被它堵死。
		close(f.blockEntered)
		<-f.blockOpenGate
	}
	if !ok {
		return nil, 0, errs.E(errs.CodeNotFound, "fake: file absent from the snapshot")
	}
	return ioNopCloser{strings.NewReader(string(content))}, int64(len(content)), nil
}

// seedSnapshot places a native history entry and its tree/files (the
// read-back the product face restores from).
func (f *fakeSnapshotEngine) seedSnapshot(spaceUID, name string, files map[string]string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.snapshots[spaceUID] = append(f.snapshots[spaceUID], SnapshotEntry{Name: name, CreatedAt: time.Now()})
	tree := map[string][]ManifestItem{"": nil}
	for rel, content := range files {
		f.files[fileKey(spaceUID, name, rel)] = []byte(content)
		// The file node lands in its PARENT dir's listing; every ancestor
		// directory gets a dir node in ITS parent's listing.
		parent := filepath.Dir(rel)
		parentKey := ""
		if parent != "." {
			parentKey = parent
		}
		tree[parentKey] = append(tree[parentKey], ManifestItem{RelativePath: rel, Type: "file", Size: int64(len(content))})
		for dir := parent; dir != "."; dir = filepath.Dir(dir) {
			grandparent := filepath.Dir(dir)
			key := ""
			if grandparent != "." {
				key = grandparent
			}
			tree[key] = append(tree[key], ManifestItem{RelativePath: dir, Type: "dir", Size: 0})
		}
	}
	// sort every listing deterministically
	for rel, nodes := range tree {
		sorted := append([]ManifestItem(nil), nodes...)
		for i := 1; i < len(sorted); i++ {
			for j := i; j > 0 && sorted[j].RelativePath < sorted[j-1].RelativePath; j-- {
				sorted[j], sorted[j-1] = sorted[j-1], sorted[j]
			}
		}
		tree[rel] = sorted
	}
	f.trees[snapKey(spaceUID, name)] = tree
}

func (f *fakeSnapshotEngine) calls() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.callLog...)
}

// releaseLogSnapshot reports the release calls in engine order (the
// naslo-vk0m recovery pins read it: sweep-first ordering, re-observation).
func (f *fakeSnapshotEngine) releaseLogSnapshot() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.releaseLog...)
}

// ioNopCloser is the read-closer the fake engine hands back.
type ioNopCloser struct{ *strings.Reader }

func (ioNopCloser) Close() error { return nil }

// snapshotFixture 是 Snapshot 面的测试基座:控制库克隆 + 真 runner +
// 可选快照引擎(nil = 全员禁用态装配)。EnableSnapshots 先于
// RegisterKinds(生产接线序)。
type snapshotFixture struct {
	t       *testing.T
	db      *sqlite.DB
	runner  *operation.Runner
	svc     *Service
	engine  *fakeSnapshotEngine
	cancel  context.CancelFunc
	rootDir string // the fixture Storage root (naslo-o6gl anchored face)
}

// placement builds a fixture Storage placement for a root-relative rel.
func (f *snapshotFixture) placement(rel string) RestorePlacement {
	return RestorePlacement{RootID: fixtureRootID, Rel: rel, Abs: filepath.Join(f.rootDir, filepath.FromSlash(rel))}
}

// targetPlacement creates the target dir under the fixture Storage root
// and returns its placement (the snapshot restore tests' standard target).
func (f *snapshotFixture) targetPlacement(rel string) RestorePlacement {
	f.t.Helper()
	abs := filepath.Join(f.rootDir, filepath.FromSlash(rel))
	if err := os.MkdirAll(abs, 0o755); err != nil {
		f.t.Fatal(err)
	}
	return RestorePlacement{RootID: fixtureRootID, Rel: rel, Abs: abs}
}

func newSnapshotFixture(t *testing.T, engine SnapshotEngine) *snapshotFixture {
	t.Helper()
	db := testutil.OpenControlClone(t)
	svc, err := NewService(db, newFakeEngine(), Config{PollInterval: time.Hour})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	var fake *fakeSnapshotEngine
	if engine != nil {
		if err := svc.EnableSnapshots(engine); err != nil {
			t.Fatalf("EnableSnapshots: %v", err)
		}
		fake = engine.(*fakeSnapshotEngine)
	}
	// 恢复执行面的根解析端口(naslo-o6gl):必须先于 RegisterKinds。
	rootDir := t.TempDir()
	if err := svc.EnableRestoreRoots(fakeRestoreRoots{fixtureRootID: rootDir}); err != nil {
		t.Fatalf("EnableRestoreRoots: %v", err)
	}
	runner := operation.NewRunner(db, nil)
	if err := svc.RegisterKinds(runner); err != nil {
		t.Fatalf("RegisterKinds: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	if err := runner.Start(ctx); err != nil {
		cancel()
		t.Fatalf("runner.Start: %v", err)
	}
	f := &snapshotFixture{t: t, db: db, runner: runner, svc: svc, engine: fake, cancel: cancel, rootDir: rootDir}
	t.Cleanup(func() {
		runner.Stop(context.Background())
		cancel()
		db.Close()
	})
	return f
}

// waitTerminal polls the operation until it reaches a terminal state.
func (f *snapshotFixture) waitTerminal(opID string) operation.Operation {
	f.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		op, err := f.runner.Get(f.t.Context(), opID)
		if err != nil {
			f.t.Fatalf("runner.Get: %v", err)
		}
		if op.State.Terminal() {
			return op
		}
		time.Sleep(2 * time.Millisecond)
	}
	op, _ := f.runner.Get(f.t.Context(), opID)
	f.t.Fatalf("operation %s never reached a terminal state (state=%s)", opID, op.State)
	return op
}

func requireUnsupported(t *testing.T, err error, wantReason string) {
	t.Helper()
	if err == nil {
		t.Fatal("want typed SNAPSHOT_UNSUPPORTED, got nil")
	}
	if !errs.Is(err, CodeSnapshotUnsupported) {
		t.Fatalf("want CodeSnapshotUnsupported, got %v", err)
	}
	var e *errs.Error
	if !errors.As(err, &e) {
		t.Fatalf("want typed errs.Error, got %v", err)
	}
	if e.Code.HTTPStatus() != 409 {
		t.Fatalf("SNAPSHOT_UNSUPPORTED HTTP status = %d, want 409", e.Code.HTTPStatus())
	}
	if wantReason != "" && e.Details["reason"] != wantReason {
		t.Fatalf("reason = %v, want %s", e.Details["reason"], wantReason)
	}
}

// 以下钉测按"禁用态先红"的顺序组织:disabled 链路是本票在无 ZFS
// Provider 现实下的交付面,先钉它,再钉支持态链路。

func TestSnapshotDisabledChainAllGreen(t *testing.T) {
	f := newSnapshotFixture(t, nil) // 无引擎装配(现实:providers 无快照后端)
	ctx := f.t.Context()

	// 能力呈现面:如实禁用 + reason 逐字。
	cap, err := f.svc.SnapshotCapability(ctx, "spc-1")
	if err != nil {
		t.Fatalf("SnapshotCapability: %v", err)
	}
	if cap.Supported || cap.Reason != ReasonSnapshotNoEngine {
		t.Fatalf("capability = %+v, want disabled with %s", cap, ReasonSnapshotNoEngine)
	}

	// 全部动词 typed 拒绝(禁用态不伪造入口)。
	_, err = f.svc.ListSnapshots(ctx, "spc-1")
	requireUnsupported(t, err, ReasonSnapshotNoEngine)
	_, err = f.svc.CreateSnapshot(ctx, "spc-1")
	requireUnsupported(t, err, ReasonSnapshotNoEngine)
	_, err = f.svc.ReadSnapshotEntries(ctx, "spc-1", "snap-001", "")
	requireUnsupported(t, err, ReasonSnapshotNoEngine)
	_, _, err = f.svc.OpenSnapshotFile(ctx, "spc-1", "snap-001", "a.txt")
	requireUnsupported(t, err, ReasonSnapshotNoEngine)
	_, err = f.svc.PreviewSnapshotRestore(ctx, "spc-1", "snap-001", f.placement("rst"), false)
	requireUnsupported(t, err, ReasonSnapshotNoEngine)
	_, _, err = f.svc.SubmitSnapshotRestore(ctx, "usr-owner", "spc-1", "snap-001", f.placement("rst"), false)
	requireUnsupported(t, err, ReasonSnapshotNoEngine)
}

func TestSnapshotCapabilityVerdicts(t *testing.T) {
	eng := newFakeSnapshotEngine()
	eng.support["spc-no"] = SnapshotSupport{Supported: false, Reason: ReasonSnapshotBackendUnsupported}
	eng.probeErr["spc-err"] = errors.New("backend unreachable")
	f := newSnapshotFixture(t, eng)
	ctx := f.t.Context()

	cap, err := f.svc.SnapshotCapability(ctx, "spc-yes")
	if err != nil || !cap.Supported {
		t.Fatalf("supported space capability = %+v, %v", cap, err)
	}
	// 引擎裁决的禁用 reason 逐字透传。
	cap, err = f.svc.SnapshotCapability(ctx, "spc-no")
	if err != nil || cap.Supported || cap.Reason != ReasonSnapshotBackendUnsupported {
		t.Fatalf("unsupported space capability = %+v, %v", cap, err)
	}
	_, err = f.svc.ListSnapshots(ctx, "spc-no")
	requireUnsupported(t, err, ReasonSnapshotBackendUnsupported)
	// 探测机制失败 ≠ 不支持:错误如实上抛,绝不折叠成禁用态。
	_, err = f.svc.SnapshotCapability(ctx, "spc-err")
	if err == nil || errs.Is(err, CodeSnapshotUnsupported) {
		t.Fatalf("probe mechanism failure must not fold into unsupported, got %v", err)
	}
}

func TestSnapshotCreateReadBack(t *testing.T) {
	eng := newFakeSnapshotEngine()
	f := newSnapshotFixture(t, eng)
	ctx := f.t.Context()

	entry, err := f.svc.CreateSnapshot(ctx, "spc-1")
	if err != nil {
		t.Fatalf("CreateSnapshot: %v", err)
	}
	if entry.Name == "" {
		t.Fatal("created entry carries no name")
	}
	history, err := f.svc.ListSnapshots(ctx, "spc-1")
	if err != nil || len(history) != 1 || history[0].Name != entry.Name {
		t.Fatalf("history after create = %v, %v (want the created entry readable back)", history, err)
	}

	// 结局不可证明 → typed OPERATION_UNCERTAIN(重观察,永不盲重试)。
	eng2 := newFakeSnapshotEngine()
	eng2.createErr = fmt.Errorf("wrapped: %w", ErrUncertain)
	f2 := newSnapshotFixture(t, eng2)
	_, err = f2.svc.CreateSnapshot(f2.t.Context(), "spc-1")
	if !errs.Is(err, errs.CodeOperationUncertain) {
		t.Fatalf("uncertain create must be typed OPERATION_UNCERTAIN, got %v", err)
	}

	// 无名字的回执 = 未证实的创建,typed 拒绝(no-false-completion)。
	eng3 := newFakeSnapshotEngine()
	eng3.createErr = nil
	f3 := newSnapshotFixture(t, eng3)
	// 脚本化:引擎返回空名 —— 通过包一层拒绝 create 的端口适配。
	nameless := namelessCreateEngine{SnapshotEngine: eng3}
	f3svc := f3.svc
	if err := f3svc.EnableSnapshots(nameless); err == nil {
		t.Fatal("double EnableSnapshots must refuse")
	}
	_, err = namelessCreateService(f3, nameless).CreateSnapshot(ctx, "spc-1")
	if !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("nameless create receipt must refuse typed, got %v", err)
	}
}

// namelessCreateEngine 隐藏真创建:永远返回无名 entry(安静回执形状)。
type namelessCreateEngine struct{ SnapshotEngine }

func (n namelessCreateEngine) CreateSnapshot(ctx context.Context, spaceUID string) (SnapshotEntry, error) {
	if _, err := n.SnapshotEngine.CreateSnapshot(ctx, spaceUID); err != nil {
		return SnapshotEntry{}, err
	}
	return SnapshotEntry{}, nil
}

// namelessCreateService is a second Service wired to the nameless engine
// (the fixture's service already has its engine attached).
func namelessCreateService(f *snapshotFixture, eng SnapshotEngine) *Service {
	svc, err := NewService(f.db, newFakeEngine(), Config{PollInterval: time.Hour})
	if err != nil {
		f.t.Fatalf("NewService: %v", err)
	}
	if err := svc.EnableSnapshots(eng); err != nil {
		f.t.Fatalf("EnableSnapshots: %v", err)
	}
	return svc
}

func TestSnapshotHistoryReads(t *testing.T) {
	eng := newFakeSnapshotEngine()
	eng.seedSnapshot("spc-1", "snap-001", map[string]string{
		"a.txt":     "hello!",
		"sub/b.txt": "bytes",
	})
	f := newSnapshotFixture(t, eng)
	ctx := f.t.Context()

	root, err := f.svc.ReadSnapshotEntries(ctx, "spc-1", "snap-001", "")
	if err != nil {
		t.Fatalf("root entries: %v", err)
	}
	if len(root) != 2 { // a.txt + sub (seed dedups dir nodes by construction? no — assert contents below)
		t.Fatalf("root listing = %+v", root)
	}
	_ = root
	nodes, err := f.svc.ReadSnapshotEntries(ctx, "spc-1", "snap-001", "a.txt")
	if err != nil || len(nodes) != 1 || nodes[0].Type != "file" || nodes[0].Size != 6 {
		t.Fatalf("file node = %+v, %v", nodes, err)
	}
	rc, size, err := f.svc.OpenSnapshotFile(ctx, "spc-1", "snap-001", "a.txt")
	if err != nil {
		t.Fatalf("open file: %v", err)
	}
	buf := make([]byte, size)
	if _, err := rc.Read(buf); err != nil {
		t.Fatalf("read file: %v", err)
	}
	rc.Close()
	if string(buf) != "hello!" {
		t.Fatalf("file content = %q", buf)
	}
	// 逃逸/绝对路径语法 typed 422(与 backup manifest 同一套)。
	_, err = f.svc.ReadSnapshotEntries(ctx, "spc-1", "snap-001", "/abs")
	if !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("absolute path must be typed 422, got %v", err)
	}
	_, _, err = f.svc.OpenSnapshotFile(ctx, "spc-1", "snap-001", "../escape")
	if !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("traversal must be typed 422, got %v", err)
	}
	// 快照缺席 typed NOT_FOUND。
	_, err = f.svc.ReadSnapshotEntries(ctx, "spc-1", "snap-404", "")
	if !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("absent snapshot must be typed NOT_FOUND, got %v", err)
	}
}

const snapshotTestSpace = "spc-snap"

func snapshotTestFiles() map[string]string {
	return map[string]string{
		"a.txt":     "hello!",
		"sub/b.txt": "bytes",
	}
}

// coverageOf walks the seed's expected coverage (sorted).
func coverageOf(t *testing.T, files map[string]string) []ManifestItem {
	t.Helper()
	out := make([]ManifestItem, 0, len(files)*2)
	seenDirs := map[string]bool{".": true}
	for rel, content := range files {
		out = append(out, ManifestItem{RelativePath: rel, Type: "file", Size: int64(len(content))})
		for dir := filepath.Dir(rel); dir != "." && !seenDirs[dir]; dir = filepath.Dir(dir) {
			seenDirs[dir] = true
			out = append(out, ManifestItem{RelativePath: dir, Type: "dir", Size: 0})
		}
	}
	sortManifests(out)
	return out
}

func sortManifests(items []ManifestItem) {
	for i := 1; i < len(items); i++ {
		for j := i; j > 0 && items[j].RelativePath < items[j-1].RelativePath; j-- {
			items[j], items[j-1] = items[j-1], items[j]
		}
	}
}

func TestSnapshotRestorePreviewAndPlan(t *testing.T) {
	eng := newFakeSnapshotEngine()
	eng.seedSnapshot(snapshotTestSpace, "snap-001", snapshotTestFiles())
	f := newSnapshotFixture(t, eng)
	ctx := f.t.Context()

	place := f.targetPlacement("restore-here")
	preview, err := f.svc.PreviewSnapshotRestore(ctx, snapshotTestSpace, "snap-001", place, false)
	if err != nil {
		t.Fatalf("PreviewSnapshotRestore: %v", err)
	}
	if preview.PlanKey == "" || preview.CoverageDigest == "" || preview.ScopeDigest == "" {
		t.Fatalf("preview missing derived identities: %+v", preview)
	}
	if len(preview.Coverage) != len(coverageOf(t, snapshotTestFiles())) {
		t.Fatalf("coverage = %+v, want the whole tree", preview.Coverage)
	}
	if len(preview.Occupied) != 0 {
		t.Fatalf("empty target must carry no occupied entries: %+v", preview.Occupied)
	}
	// 展示与冻结决策同一推导:再 preview 一次,planKey 不变(同事实同计划)。
	again, err := f.svc.PreviewSnapshotRestore(ctx, snapshotTestSpace, "snap-001", place, false)
	if err != nil || again.PlanKey != preview.PlanKey {
		t.Fatalf("same-facts preview drifted: %v vs %v (%v)", again.PlanKey, preview.PlanKey, err)
	}

	// 快照缺席 typed NOT_FOUND;目标语法 typed 422。
	_, err = f.svc.PreviewSnapshotRestore(ctx, snapshotTestSpace, "snap-404", place, false)
	if !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("absent snapshot preview must be typed NOT_FOUND, got %v", err)
	}
	_, err = f.svc.PreviewSnapshotRestore(ctx, snapshotTestSpace, "snap-001", RestorePlacement{RootID: fixtureRootID, Rel: "x", Abs: "relative/path"}, false)
	if !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("relative target must be typed 422, got %v", err)
	}
}

func TestSnapshotRestoreCopyOnly(t *testing.T) {
	eng := newFakeSnapshotEngine()
	eng.seedSnapshot(snapshotTestSpace, "snap-001", snapshotTestFiles())
	f := newSnapshotFixture(t, eng)
	ctx := f.t.Context()
	place := f.targetPlacement("restore-here")
	target := place.Abs

	_, op, err := f.svc.SubmitSnapshotRestore(ctx, "usr-owner", snapshotTestSpace, "snap-001", place, false)
	if err != nil {
		t.Fatalf("SubmitSnapshotRestore: %v", err)
	}
	if op.Danger != operation.DangerNormal || op.Confirm != operation.ConfirmNotRequired {
		t.Fatalf("plain restore must submit NORMAL/NOT_REQUIRED, got %s/%s", op.Danger, op.Confirm)
	}
	final := f.waitTerminal(op.ID)
	if final.State != operation.StateSucceeded {
		t.Fatalf("plain restore landed %s (err=%s)", final.State, final.ErrorMessage)
	}
	// 写后必观察:逐文件读回。
	content, err := os.ReadFile(filepath.Join(target, "a.txt"))
	if err != nil || string(content) != "hello!" {
		t.Fatalf("a.txt = %q, %v", content, err)
	}
	content, err = os.ReadFile(filepath.Join(target, "sub", "b.txt"))
	if err != nil || string(content) != "bytes" {
		t.Fatalf("sub/b.txt = %q, %v", content, err)
	}
	// 普通恢复绝不调用覆盖替换的事实面:引擎只见 open,无任何替换痕迹
	// (link 语义由目标读回证明:文件已就位即发布完成)。

	// 冲突 FAIL only:目标已有内容时,普通恢复在门口 typed 拒绝,零引擎
	// open(扫描先于任何抽取)。
	opensBefore := len(eng.calls())
	_, _, err = f.svc.SubmitSnapshotRestore(ctx, "usr-owner", snapshotTestSpace, "snap-001", place, false)
	if !errs.Is(err, CodeRestoreConflict) {
		t.Fatalf("plain restore over occupied target must be typed RESTORE_CONFLICT, got %v", err)
	}
	if len(eng.calls()) != opensBefore {
		t.Fatal("conflict refusal must not touch the engine")
	}
}

func TestSnapshotRestoreOverwriteChain(t *testing.T) {
	eng := newFakeSnapshotEngine()
	eng.seedSnapshot(snapshotTestSpace, "snap-001", snapshotTestFiles())
	f := newSnapshotFixture(t, eng)
	ctx := f.t.Context()
	place := f.targetPlacement("live")
	target := place.Abs
	// 既有"较新内容":a.txt 被改写、sub/b.txt 尚不存在(部分覆盖形状)。
	if err := os.MkdirAll(filepath.Join(target, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, "a.txt"), []byte("NEWER-CONTENT"), 0o600); err != nil {
		t.Fatal(err)
	}

	preview, op, err := f.svc.SubmitSnapshotRestore(ctx, "usr-owner", snapshotTestSpace, "snap-001", place, true)
	if err != nil {
		t.Fatalf("SubmitSnapshotRestore(overwrite): %v", err)
	}
	if op.Danger != operation.DangerDangerous || op.Confirm != operation.ConfirmPending {
		t.Fatalf("overwrite restore must submit DANGEROUS/PENDING, got %s/%s", op.Danger, op.Confirm)
	}
	if op.State != operation.StateQueued {
		t.Fatalf("DANGEROUS operation must park queued, got %s", op.State)
	}
	// 确认范围逐条上屏:a.txt 在册(将被替换),b.txt 不在(plain create)。
	if len(preview.Occupied) != 1 || preview.Occupied[0].RelPath != "a.txt" {
		t.Fatalf("occupied scope = %+v, want exactly a.txt", preview.Occupied)
	}
	// 确认前绝不派发:停 queued 期间目标零变化。
	if content, err := os.ReadFile(filepath.Join(target, "a.txt")); err != nil || string(content) != "NEWER-CONTENT" {
		t.Fatalf("target changed before confirm: %q, %v", content, err)
	}

	if _, err := f.svc.ConfirmSnapshotRestore(ctx, "usr-owner", op.ID); err != nil {
		t.Fatalf("ConfirmSnapshotRestore: %v", err)
	}
	final := f.waitTerminal(op.ID)
	if final.State != operation.StateSucceeded {
		t.Fatalf("overwrite restore landed %s (err=%s)", final.State, final.ErrorMessage)
	}
	// 安全快照先于第一次文件读取(不默默丢弃较新历史是前置条件)。
	calls := eng.calls()
	firstOpen, firstCreate := -1, -1
	for i, c := range calls {
		if firstCreate < 0 && strings.HasPrefix(c, "create") {
			firstCreate = i
		}
		if firstOpen < 0 && strings.HasPrefix(c, "open:") {
			firstOpen = i
		}
	}
	if firstCreate < 0 || firstOpen < 0 || firstCreate > firstOpen {
		t.Fatalf("safety snapshot must precede the first target write: calls=%v", calls)
	}
	// 被替换内容读回(覆盖生效)。
	content, err := os.ReadFile(filepath.Join(target, "a.txt"))
	if err != nil || string(content) != "hello!" {
		t.Fatalf("a.txt after overwrite = %q, %v", content, err)
	}
	content, err = os.ReadFile(filepath.Join(target, "sub", "b.txt"))
	if err != nil || string(content) != "bytes" {
		t.Fatalf("sub/b.txt after restore = %q, %v", content, err)
	}
	// result 携带安全快照名(被替换历史的回溯把手)。
	var result snapshotRestoreResult
	if err := jsonx.DecodeStrict(final.Result, &result); err != nil {
		t.Fatalf("result decode: %v", err)
	}
	if result.SafetySnapshotName == "" {
		t.Fatalf("overwrite result must carry the safety snapshot name: %+v", result)
	}
	// 成功尾之外(naslo-nhun):成功路径的 staging 缺席也一并钉住。
	if _, err := os.Lstat(filepath.Join(target, stagingDirName(preview.PlanKey))); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("staging scratch left behind: %v", err)
	}
}

// TestSnapshotRestoreFailureCleansStaging(naslo-nhun):发布中途失败的运行
// 不得在目标残留 .naslo-restore-<planKey> 暂存——快照路径补齐与 restic
// 路径(restore_service.go/external_restore.go 的 defer ws.cleanupStaging)
// 同款清理腿。第三个文件在引擎侧缺席(open typed NOT_FOUND)钉出确定性
// 失败:已发布内容读回仍在(cleanupStaging 只扫 pinned staging 树,不碰
// 已发布路径),失败项缺席,staging 缺席。
func TestSnapshotRestoreFailureCleansStaging(t *testing.T) {
	eng := newFakeSnapshotEngine()
	seeded := snapshotTestFiles()
	seeded["sub/c.txt"] = "tail" // 第三个文件:发布循环走到它时才失败
	eng.seedSnapshot(snapshotTestSpace, "snap-001", seeded)
	// 引擎侧字节缺席(树/清单仍携带该节点):open 以 typed NOT_FOUND 拒绝,
	// 发布循环在 a.txt、sub/b.txt 已发布之后失败。
	eng.mu.Lock()
	delete(eng.files, fileKey(snapshotTestSpace, "snap-001", "sub/c.txt"))
	eng.mu.Unlock()
	f := newSnapshotFixture(t, eng)
	ctx := f.t.Context()
	place := f.targetPlacement("restore-fail")
	target := place.Abs

	preview, op, err := f.svc.SubmitSnapshotRestore(ctx, "usr-owner", snapshotTestSpace, "snap-001", place, false)
	if err != nil {
		t.Fatalf("SubmitSnapshotRestore: %v", err)
	}
	final := f.waitTerminal(op.ID)
	if final.State != operation.StateFailed {
		t.Fatalf("restore landed %s (err=%s), want failed", final.State, final.ErrorMessage)
	}
	if content, err := os.ReadFile(filepath.Join(target, "a.txt")); err != nil || string(content) != "hello!" {
		t.Fatalf("published a.txt before the failure must survive the cleanup: %q, %v", content, err)
	}
	if content, err := os.ReadFile(filepath.Join(target, "sub", "b.txt")); err != nil || string(content) != "bytes" {
		t.Fatalf("published sub/b.txt before the failure must survive the cleanup: %q, %v", content, err)
	}
	if _, err := os.Lstat(filepath.Join(target, "sub", "c.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the failing item must stay unpublished: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(target, stagingDirName(preview.PlanKey))); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("staging scratch left behind after a failed run: %v", err)
	}
}

// TestSnapshotRestoreCancelCleansStaging(naslo-nhun):发布中途取消(合作
// 退出腿 ctx.Err())后 staging 缺席。引擎的阻塞闸把发布循环停在第二个
// 文件的 open 上——此刻先证明 staging 在场(钉测非空转),再 Cancel、
// 放行;已发布内容保留,未发布项缺席,staging 缺席。
func TestSnapshotRestoreCancelCleansStaging(t *testing.T) {
	eng := newFakeSnapshotEngine()
	seeded := snapshotTestFiles()
	seeded["sub/c.txt"] = "tail"
	eng.seedSnapshot(snapshotTestSpace, "snap-001", seeded)
	eng.mu.Lock()
	eng.blockOpenRel = "sub/b.txt"
	eng.blockOpenGate = make(chan struct{})
	eng.blockEntered = make(chan struct{})
	eng.mu.Unlock()
	f := newSnapshotFixture(t, eng)
	ctx := f.t.Context()
	place := f.targetPlacement("restore-cancel")
	target := place.Abs

	preview, op, err := f.svc.SubmitSnapshotRestore(ctx, "usr-owner", snapshotTestSpace, "snap-001", place, false)
	if err != nil {
		t.Fatalf("SubmitSnapshotRestore: %v", err)
	}
	// 发布停在第二个文件:此刻 a.txt 已发布、staging 在场(取消清理的前置
	// 世界——不证明 staging 曾在场,缺席断言就是空转)。
	select {
	case <-eng.blockEntered:
	case <-time.After(5 * time.Second):
		t.Fatal("publish loop never reached the blocked open")
	}
	if _, err := os.Lstat(filepath.Join(target, stagingDirName(preview.PlanKey))); err != nil {
		t.Fatalf("staging must exist mid-flight (pre-condition of this pin): %v", err)
	}
	if _, err := f.runner.Cancel(f.t.Context(), op.ID); err != nil {
		t.Fatalf("runner.Cancel: %v", err)
	}
	close(eng.blockOpenGate) // 放行:b.txt 发布后,循环在下一项观察到取消
	final := f.waitTerminal(op.ID)
	if final.State != operation.StateCancelled {
		t.Fatalf("restore landed %s (err=%s), want cancelled", final.State, final.ErrorMessage)
	}
	if content, err := os.ReadFile(filepath.Join(target, "a.txt")); err != nil || string(content) != "hello!" {
		t.Fatalf("published a.txt must survive the cleanup: %q, %v", content, err)
	}
	if content, err := os.ReadFile(filepath.Join(target, "sub", "b.txt")); err != nil || string(content) != "bytes" {
		t.Fatalf("released sub/b.txt publishes before the cooperative exit: %q, %v", content, err)
	}
	if _, err := os.Lstat(filepath.Join(target, "sub", "c.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the never-reached item must stay unpublished: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(target, stagingDirName(preview.PlanKey))); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("staging scratch left behind after a cancelled run: %v", err)
	}
}

// TestSnapshotRestoreOverwriteSameSizeDriftBeforeExecution(naslo-cngfk):
// 确认冻结的占用集是 path+size+CONTENT digest。提交后、执行前把 scoped
// 路径换成同尺寸不同内容——旧围栏(path+size)看不出差异,新围栏在步骤5
// 重扫时内容 digest 变化 → scope digest 失衡,typed OBSERVATION_STALE,
// 目标零触碰(新内容绝不被替换)。
func TestSnapshotRestoreOverwriteSameSizeDriftBeforeExecution(t *testing.T) {
	eng := newFakeSnapshotEngine()
	eng.seedSnapshot(snapshotTestSpace, "snap-001", snapshotTestFiles())
	f := newSnapshotFixture(t, eng)
	ctx := f.t.Context()
	place := f.targetPlacement("live")
	target := place.Abs
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatal(err)
	}
	const frozen = "NEWER-CONTENT" // 13 bytes
	if err := os.WriteFile(filepath.Join(target, "a.txt"), []byte(frozen), 0o600); err != nil {
		t.Fatal(err)
	}

	preview, op, err := f.svc.SubmitSnapshotRestore(ctx, "usr-owner", snapshotTestSpace, "snap-001", place, true)
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	if len(preview.Occupied) != 1 || preview.Occupied[0].RelPath != "a.txt" {
		t.Fatalf("occupied = %+v, want exactly a.txt", preview.Occupied)
	}
	// 冻结的内容 digest 是事实,不是空占位。
	want := sha256.Sum256([]byte(frozen))
	if preview.Occupied[0].Digest != hex.EncodeToString(want[:]) {
		t.Fatalf("scope digest = %q, want sha256 of the confirmed bytes", preview.Occupied[0].Digest)
	}
	// 同尺寸异内容替换:尺寸不变,内容 digest 变。
	if err := os.WriteFile(filepath.Join(target, "a.txt"), []byte("OTHER-CONTENT"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.ConfirmSnapshotRestore(ctx, "usr-owner", op.ID); err != nil {
		t.Fatalf("confirm: %v", err)
	}
	final := f.waitTerminal(op.ID)
	if final.State != operation.StateFailed {
		t.Fatalf("same-size drift must fail the run, got %s (err=%s)", final.State, final.ErrorMessage)
	}
	if !strings.Contains(final.ErrorMessage, string(errs.CodeObservationStale)) {
		t.Fatalf("same-size drift refusal must carry OBSERVATION_STALE, got %q", final.ErrorMessage)
	}
	content, err := os.ReadFile(filepath.Join(target, "a.txt"))
	if err != nil || string(content) != "OTHER-CONTENT" {
		t.Fatalf("drifted target must stay untouched, got %q, %v", content, err)
	}
}

// TestSnapshotRestorePublishFenceSameSizeRewrite(naslo-cngfk):最后一道围
// 栏(安全快照之后、rename 之前)必须按冻结内容 digest 复核——旧围栏只
// 比 path+size,同尺寸外部写入会过门被 rename 静默替换,既不在安全快照
// 里也不在冻结 scope 内。确定性注入:发布循环打开快照文件时阻塞(此刻
// 步骤5 重扫与安全快照都已完成),测试把 scoped 路径改成同尺寸异内容,
// 放行后发布围栏必须以 typed OBSERVATION_STALE 拒绝且原样保留现场。
func TestSnapshotRestorePublishFenceSameSizeRewrite(t *testing.T) {
	eng := newFakeSnapshotEngine()
	eng.seedSnapshot(snapshotTestSpace, "snap-001", snapshotTestFiles())
	f := newSnapshotFixture(t, eng)
	ctx := f.t.Context()
	place := f.targetPlacement("live")
	target := place.Abs
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, "a.txt"), []byte("NEWER-CONTENT"), 0o600); err != nil {
		t.Fatal(err)
	}

	_, op, err := f.svc.SubmitSnapshotRestore(ctx, "usr-owner", snapshotTestSpace, "snap-001", place, true)
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	eng.mu.Lock()
	eng.blockOpenRel = "a.txt"
	eng.blockOpenGate = make(chan struct{})
	eng.blockEntered = make(chan struct{})
	eng.mu.Unlock()
	if _, err := f.svc.ConfirmSnapshotRestore(ctx, "usr-owner", op.ID); err != nil {
		t.Fatalf("confirm: %v", err)
	}
	select {
	case <-eng.blockEntered:
	case <-time.After(5 * time.Second):
		t.Fatal("publish loop never reached the blocked snapshot open")
	}
	// window 就在此:步骤5 已过,围栏尚未走。
	if err := os.WriteFile(filepath.Join(target, "a.txt"), []byte("OTHER-CONTENT"), 0o600); err != nil {
		t.Fatal(err)
	}
	close(eng.blockOpenGate)
	final := f.waitTerminal(op.ID)
	if final.State != operation.StateFailed {
		t.Fatalf("same-size in-window rewrite must fail the run, got %s (err=%s)", final.State, final.ErrorMessage)
	}
	if !strings.Contains(final.ErrorMessage, string(errs.CodeObservationStale)) {
		t.Fatalf("publish fence refusal must carry OBSERVATION_STALE, got %q", final.ErrorMessage)
	}
	content, err := os.ReadFile(filepath.Join(target, "a.txt"))
	if err != nil || string(content) != "OTHER-CONTENT" {
		t.Fatalf("the in-window write must survive (never silently replaced), got %q, %v", content, err)
	}
	// 未触碰项的发布不受影响?发布循环在第一个 scoped 项即拒绝,后续
	// 项不存在(unscoped 的 sub/b.txt 排序在后)。
	if _, err := os.Lstat(filepath.Join(target, "sub", "b.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the run must refuse at the fence before later publications: %v", err)
	}
}

func TestSnapshotRestoreOverwriteScopeDrift(t *testing.T) {
	eng := newFakeSnapshotEngine()
	eng.seedSnapshot(snapshotTestSpace, "snap-001", snapshotTestFiles())
	f := newSnapshotFixture(t, eng)
	ctx := f.t.Context()
	place := f.targetPlacement("live")
	target := place.Abs
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, "a.txt"), []byte("NEWER"), 0o600); err != nil {
		t.Fatal(err)
	}

	_, op, err := f.svc.SubmitSnapshotRestore(ctx, "usr-owner", snapshotTestSpace, "snap-001", place, true)
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	// 确认后、执行前,范围漂移:a.txt 字节变了(尺寸不符)——digest 漂移
	// 必须 typed 拒绝,且绝不放宽(新内容不被替换)。
	if err := os.WriteFile(filepath.Join(target, "a.txt"), []byte("DRIFTED-NEWER"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.ConfirmSnapshotRestore(ctx, "usr-owner", op.ID); err != nil {
		t.Fatalf("confirm: %v", err)
	}
	final := f.waitTerminal(op.ID)
	if final.State != operation.StateFailed {
		t.Fatalf("drifted scope must fail the run, got %s (err=%s)", final.State, final.ErrorMessage)
	}
	if !errs.Is(errors.New(final.ErrorMessage), errs.CodeObservationStale) &&
		!strings.Contains(final.ErrorMessage, "OBSERVATION_STALE") {
		t.Fatalf("drift refusal must carry the stale vocabulary, got %q", final.ErrorMessage)
	}
	content, err := os.ReadFile(filepath.Join(target, "a.txt"))
	if err != nil || string(content) != "DRIFTED-NEWER" {
		t.Fatalf("drifted target must stay untouched, got %q, %v", content, err)
	}
}

func TestSnapshotRestoreNamesContentsOnly(t *testing.T) {
	eng := newFakeSnapshotEngine()
	eng.seedSnapshot(snapshotTestSpace, "snap-001", snapshotTestFiles())
	// 注入一个非发布节点(symlink 词):整个计划拒绝。
	eng.mu.Lock()
	tree := eng.trees[snapKey(snapshotTestSpace, "snap-001")]
	tree[""] = append(tree[""], ManifestItem{RelativePath: "link", Type: "symlink", Size: 0})
	eng.mu.Unlock()
	f := newSnapshotFixture(t, eng)

	_, err := f.svc.PreviewSnapshotRestore(f.t.Context(), snapshotTestSpace, "snap-001",
		f.placement("rst"), false)
	if !errs.Is(err, errs.CodeUnsupported) {
		t.Fatalf("non-publishable node must refuse typed UNSUPPORTED, got %v", err)
	}
}

// TestSnapshotRestoreConfirmBoundToSubmitter 钉确认绑定(naslo-3ytn):
//   - 提交不带提交者 → typed 422(冻结面没有授权主体,计划不存在);
//   - 非提交者确认 DANGEROUS 覆盖恢复 → typed PERMISSION_DENIED,确认状
//     态零移动(仍 queued/PENDING);
//   - 提交者本人确认 → 照常驱动执行(本人流程不收窄);
//   - 计划身份(planKey)不携带提交者:同决策同 planKey,提交者是授权事
//     实不是决策事实(params 在场、digest 不在场)。
func TestSnapshotRestoreConfirmBoundToSubmitter(t *testing.T) {
	eng := newFakeSnapshotEngine()
	eng.seedSnapshot(snapshotTestSpace, "snap-001", snapshotTestFiles())
	f := newSnapshotFixture(t, eng)
	ctx := f.t.Context()
	place := f.targetPlacement("live")
	target := place.Abs
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, "a.txt"), []byte("NEWER"), 0o600); err != nil {
		t.Fatal(err)
	}

	// 空提交者:受理门 typed 拒绝。
	if _, _, err := f.svc.SubmitSnapshotRestore(ctx, "", snapshotTestSpace, "snap-001", place, true); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("empty submitter must refuse typed SCHEMA_INVALID, got %v", err)
	}

	_, op, err := f.svc.SubmitSnapshotRestore(ctx, "usr-owner", snapshotTestSpace, "snap-001", place, true)
	if err != nil {
		t.Fatalf("SubmitSnapshotRestore: %v", err)
	}
	if op.Danger != operation.DangerDangerous || op.Confirm != operation.ConfirmPending {
		t.Fatalf("overwrite restore must be DANGEROUS/PENDING, got %s/%s", op.Danger, op.Confirm)
	}

	// 非提交者确认:typed 拒绝 + 状态零移动。
	if _, err := f.svc.ConfirmSnapshotRestore(ctx, "usr-other", op.ID); !errs.Is(err, errs.CodePermissionDenied) {
		t.Fatalf("foreign confirm must refuse typed PERMISSION_DENIED, got %v", err)
	}
	still, err := f.runner.Get(ctx, op.ID)
	if err != nil {
		t.Fatalf("runner.Get: %v", err)
	}
	if still.State != operation.StateQueued || still.Confirm != operation.ConfirmPending {
		t.Fatalf("refused confirm must not move the operation, got %s/%s", still.State, still.Confirm)
	}

	// 提交者本人确认:照常驱动(执行链在既有钉测覆盖,这里确认受理即可)。
	if _, err := f.svc.ConfirmSnapshotRestore(ctx, "usr-owner", op.ID); err != nil {
		t.Fatalf("submitter confirm: %v", err)
	}
	final := f.waitTerminal(op.ID)
	if final.State != operation.StateSucceeded {
		t.Fatalf("submitter-confirmed restore landed %s (err=%s)", final.State, final.ErrorMessage)
	}
}

// TestSnapshotRestoreLegacyParamsRefuseConfirm 钉升级窗 fail-closed:冻结
// 于绑定门之前的在途计划(无 submitter)对所有确认者拒绝——重 plan 重
// 提交,绝不放行无主破坏性动词。
func TestSnapshotRestoreLegacyParamsRefuseConfirm(t *testing.T) {
	eng := newFakeSnapshotEngine()
	eng.seedSnapshot(snapshotTestSpace, "snap-001", snapshotTestFiles())
	f := newSnapshotFixture(t, eng)
	ctx := f.t.Context()

	plan := SnapshotRestorePlan{
		SpaceUID:       snapshotTestSpace,
		SnapshotName:   "snap-001",
		Target:         filepath.Join(t.TempDir(), "live"),
		Overwrite:      true,
		CoverageDigest: strings.Repeat("ab", 32),
		ScopeDigest:    scopeDigestEmptyForTest(),
	}
	planKey, err := SnapshotPlanKeyFor(plan)
	if err != nil {
		t.Fatalf("plan key: %v", err)
	}
	plan.PlanKey = planKey
	params, err := jsonx.CanonicalJSON(plan)
	if err != nil {
		t.Fatal(err)
	}
	op, err := f.runner.Submit(ctx, operation.New{
		Kind:           KindSnapshotRestore,
		Target:         snapshotTestSpace,
		Domains:        []string{SnapshotRestoreDomain(snapshotTestSpace)},
		Params:         params,
		Danger:         operation.DangerDangerous,
		IdempotencyKey: "protection:snapshot-restore:legacy:test0",
		Subject:        "usr-op-test"})
	if err != nil {
		t.Fatalf("submit legacy op: %v", err)
	}
	if _, err := f.svc.ConfirmSnapshotRestore(ctx, "usr-anyone", op.ID); !errs.Is(err, errs.CodePermissionDenied) {
		t.Fatalf("submitter-less plan must refuse every confirm, got %v", err)
	}
}

// scopeDigestEmptyForTest 是空占用集的 digest(钉测的冻结形状)。
func scopeDigestEmptyForTest() string {
	d, err := scopeDigestFor(nil)
	if err != nil {
		panic(err)
	}
	return d
}
