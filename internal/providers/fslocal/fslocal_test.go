package fslocal

// fslocal Provider 验收测试(naslo-v3u,issue 验收三条 + 发现/诚实性):
//
//  1. 导入不移动/不重挂载/不重格式化:建真实目录树+哨兵文件,导入后
//     断言路径集合、inode、mode、mtime、文件内容逐字节全部不变;
//  2. 大目录盘点不进写事务(NX-0439 红绿,docs/lessons/
//     persistence.md §2):可计时/可计数的 OnWalk 注入点——绿测:真实
//     Provider.Import 的 Prepare 扫描期间,对写池(Mutate,单写连接)
//     的探针必须能在扫描结束前完成;红形:把同一扫描搬进写事务
//     (修复前的生产形态,旧仓 N-3 事故),探针被钉到事务提交之后—
//     —同一注入点,一红一绿,机制自证;
//  3. 重复导入被挡:同路径二次导入 typed IMPORT_BLOCKED(ALREADY_
//     IMPORTED);同 (device, inode) 身份换路径 typed IMPORT_BLOCKED
//     (IDENTITY_ALREADY_IMPORTED);被挡尝试零落行,在途意图由
//     Provider 履行 Abandon 义务;
//  4. 发现候选只读投影永不授权:Discover 结构性零落盘(New(nil) 可用、
//     真实 DB 上前后计数不变);
//  5. fail-closed 诚实性:预算超限的盘点答"不完整",导入拒绝且意图
//     ABANDONED;取消的 ctx 不产完整快照;符号链接不跟随;非目录/
//     相对路径/未装配 typed 拒绝。

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"naslo/internal/domain/storage"
	"naslo/internal/errs"
	"naslo/internal/sqlite"
	"naslo/internal/testutil"
)

// ---------- fixtures ----------

const (
	testDirs        = 20
	testFilesPerDir = 50 // 1000 files + 20 dirs + 1 root = 1021 entries
)

// buildTree 在 root 下建真实目录树(dirs 个子目录 × filesPerDir 个
// 文件 + 根哨兵文件),返回条目总数(目录+文件,含 root 自身)。
func buildTree(t *testing.T, root string, dirs, filesPerDir int) int {
	t.Helper()
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatalf("mkdir root: %v", err)
	}
	entries := 1 // root 目录自身
	for d := 0; d < dirs; d++ {
		dir := filepath.Join(root, fmt.Sprintf("d%02d", d))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", dir, err)
		}
		entries++
		for f := 0; f < filesPerDir; f++ {
			path := filepath.Join(dir, fmt.Sprintf("f%03d.bin", f))
			content := []byte(fmt.Sprintf("sentinel-%d-%d-%s\n", d, f, t.Name()))
			if err := os.WriteFile(path, content, 0o644); err != nil {
				t.Fatalf("write %s: %v", path, err)
			}
			entries++
		}
	}
	rootFile := filepath.Join(root, "sentinel-root.txt")
	if err := os.WriteFile(rootFile, []byte("root sentinel\n"), 0o644); err != nil {
		t.Fatalf("write root sentinel: %v", err)
	}
	entries++
	return entries
}

// entrySnap 是一次目录快照的可比较事实:身份(inode)、访问形态
// (mode)、时间(mtime)、大小与逐字节内容。
type entrySnap struct {
	Ino     uint64
	Mode    fs.FileMode
	Size    int64
	ModTime time.Time
	Content []byte // 仅常规文件;目录为 nil
}

func snapshotTree(t *testing.T, root string) map[string]entrySnap {
	t.Helper()
	out := map[string]entrySnap{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		s := entrySnap{Mode: info.Mode(), Size: info.Size(), ModTime: info.ModTime()}
		if st, ok := info.Sys().(*syscall.Stat_t); ok {
			s.Ino = st.Ino
		}
		if d.Type().IsRegular() {
			b, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			s.Content = b
		}
		out[path] = s
		return nil
	})
	if err != nil {
		t.Fatalf("snapshot tree %s: %v", root, err)
	}
	return out
}

func lstat(t *testing.T, path string) *syscall.Stat_t {
	t.Helper()
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatalf("lstat %s: %v", path, err)
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		t.Fatalf("lstat %s: unsupported stat result", path)
	}
	return st
}

// ---------- 1. 导入不移动、不重挂载、不重格式化 ----------

func TestImportDoesNotMoveData(t *testing.T) {
	db := testutil.OpenControlClone(t)
	ctx := context.Background()
	root := filepath.Join(t.TempDir(), "media")
	fileCount := buildTree(t, root, testDirs, testFilesPerDir)

	before := snapshotTree(t, root)
	if len(before) != fileCount {
		t.Fatalf("tree fixture: snapshot %d entries, build counted %d", len(before), fileCount)
	}
	rootSt := lstat(t, root)

	p := New(db)
	record, space, err := p.Import(ctx, "media-space", root)
	if err != nil {
		t.Fatalf("import: %v", err)
	}

	// 落账事实:路径=原目录,身份=目录 inode 对,规模=真实计数。
	if record.Path != filepath.Clean(root) {
		t.Fatalf("record path %q, want %q", record.Path, filepath.Clean(root))
	}
	if record.Device != deviceString(rootSt.Dev) || record.Inode != rootSt.Ino {
		t.Fatalf("record identity = %s:%d, want %s:%d (目录 inode 身份必须逐字一致)",
			record.Device, record.Inode, deviceString(rootSt.Dev), rootSt.Ino)
	}
	if record.EntryCount != int64(fileCount) {
		t.Fatalf("record entries = %d, want %d", record.EntryCount, fileCount)
	}
	var wantBytes int64
	for _, e := range before {
		if e.Mode.IsRegular() { // 盘点字节和只计常规文件(目录 st_size 不是数据)
			wantBytes += e.Size
		}
	}
	if record.TotalBytes != wantBytes {
		t.Fatalf("record bytes = %d, want %d", record.TotalBytes, wantBytes)
	}

	// 核心验收:导入前后目录树逐条目逐字节不变——路径集合相同,
	// inode/mode/mtime/内容全部相等(不移动、不重挂载、不重格式化;
	// mtime 不变同时证明 Provider 没有触碰数据)。
	after := snapshotTree(t, root)
	if len(after) != len(before) {
		t.Fatalf("tree entry count changed: %d -> %d", len(before), len(after))
	}
	for path, want := range before {
		got, ok := after[path]
		if !ok {
			t.Fatalf("entry %s disappeared after import", path)
		}
		if got.Ino != want.Ino {
			t.Fatalf("inode moved for %s: %d -> %d", path, want.Ino, got.Ino)
		}
		if got.Mode != want.Mode {
			t.Fatalf("mode changed for %s: %v -> %v", path, want.Mode, got.Mode)
		}
		if !got.ModTime.Equal(want.ModTime) {
			t.Fatalf("mtime touched for %s: %v -> %v", path, want.ModTime, got.ModTime)
		}
		if string(got.Content) != string(want.Content) {
			t.Fatalf("content changed byte-for-byte for %s", path)
		}
	}

	// 导入≠纳管:空间是 External/Unknown,没有绑定行(§4.1 四件事
	// 四种授权;纳管是后续显式动作)。
	if space.Management != storage.ManagementExternal || space.Availability != storage.AvailabilityUnknown {
		t.Fatalf("imported space: %+v, want External/Unknown", space)
	}
	if _, err := storage.GetBinding(ctx, db, space.UID); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("import granted a binding: %v", err)
	}
	// 台账闭合:意图 SETTLED 回填记录;记录可由空间反查。
	intents, err := storage.ListImportIntents(ctx, db)
	if err != nil || len(intents) != 1 {
		t.Fatalf("intents = %+v err %v, want 1", intents, err)
	}
	if intents[0].State != storage.ImportStateSettled || intents[0].RecordID != record.UID {
		t.Fatalf("intent not settled: %+v", intents[0])
	}
	bySpace, err := storage.GetImportBySpace(ctx, db, space.UID)
	if err != nil || bySpace.UID != record.UID {
		t.Fatalf("record by space: %+v err %v", bySpace, err)
	}
}

// ---------- 2. 大目录盘点不进写事务(NX-0439 红绿) ----------

// 注入节奏:每 20 条目回调一次并 sleep 8ms——1021 条目的扫描在
// ~410ms+ 的睡眠上度过,为"扫描期间写池可进"的断言留出确定性窗口
// (计时+计数双注入点:OnWalk 的 entriesSoFar 与 done 时序)。
const (
	probeObserveEvery = 20
	probeTickDelay    = 8 * time.Millisecond
	probeInterval     = 30 * time.Millisecond
	probeCount        = 15
)

type probeResult struct {
	latency    time.Duration
	duringScan bool
}

func TestBigDirectoryInventoryRunsOutsideWriteTransaction(t *testing.T) {
	db := testutil.OpenControlClone(t)
	ctx := context.Background()
	root := filepath.Join(t.TempDir(), "media")
	entries := buildTree(t, root, testDirs, testFilesPerDir)

	var ticks atomic.Int64
	var startedOnce sync.Once
	walkStarted := make(chan struct{})
	var scanFinished atomic.Bool

	p := &Provider{DB: db, ObserveEvery: probeObserveEvery, OnWalk: func(_ int, done bool) {
		time.Sleep(probeTickDelay) // 计时注入:扫描在注入点消耗真实时间
		ticks.Add(1)
		startedOnce.Do(func() { close(walkStarted) })
		if done {
			scanFinished.Store(true)
		}
	}}

	// 探针台账行:扫描期间反复进入写池的写入目标(自覆写 provider
	// 列,幂等无副作用)。
	probeIntent, err := storage.OpenImportIntent(ctx, db, "fslocal", filepath.Join(t.TempDir(), "probe-target"))
	if err != nil {
		t.Fatalf("open probe intent: %v", err)
	}

	type importResult struct {
		record storage.ImportRecord
		err    error
	}
	imported := make(chan importResult, 1)
	go func() {
		record, _, err := p.Import(ctx, "media", root)
		imported <- importResult{record, err}
	}()

	probes := make(chan probeResult, probeCount)
	var probeWG sync.WaitGroup
	probeWG.Add(1)
	go func() {
		defer probeWG.Done()
		defer close(probes)
		<-walkStarted // 扫描确认在途后才开始探针
		for i := 0; i < probeCount; i++ {
			time.Sleep(probeInterval)
			t0 := time.Now()
			if err := db.Mutate(ctx, func(tx *sql.Tx) error {
				_, err := tx.ExecContext(ctx,
					`UPDATE import_intents SET provider = provider WHERE id = ?`, probeIntent.UID)
				return err
			}); err != nil {
				t.Errorf("probe mutate: %v", err)
				continue
			}
			// 探针在扫描结束前完成 ⇒ 写池没被扫描钉住。
			probes <- probeResult{latency: time.Since(t0), duringScan: !scanFinished.Load()}
		}
	}()

	res := <-imported
	probeWG.Wait()

	if res.err != nil {
		t.Fatalf("import: %v", res.err)
	}
	// 可计数:落账条目数与目录树规模精确一致,扫描确实完整走过
	// 整棵树(不是被短路);注入点计数证明遍历全程被观察。
	if res.record.EntryCount != int64(entries) {
		t.Fatalf("imported entries = %d, want %d", res.record.EntryCount, entries)
	}
	if got := ticks.Load(); got < 40 {
		t.Fatalf("walk observer ticks = %d, want >= 40 (scan must run through the tree with the injection active)", got)
	}
	// 绿测核心:扫描期间写池探针全部及时完成(在 scanFinished 翻起
	// 之前完成 ⇒ 该 Mutate 与扫描全程并发,写事务没有被长扫描钉住)。
	var during, maxDuring time.Duration
	count := 0
	for pr := range probes {
		count++
		if pr.duringScan {
			during++
			if pr.latency > maxDuring {
				maxDuring = pr.latency
			}
			// 延迟量级只记录不判定:300ms 墙钟上限是负载敏感的假断言
			// (探针及时完成的事实已由 during 计数承载;红腿的 ≥250ms
			// 下界才是确定性的量级分离证明)。
		}
	}
	if count != probeCount {
		t.Fatalf("probes completed = %d, want %d", count, probeCount)
	}
	if during < 5 {
		t.Fatalf("probes finishing during the scan = %d, want >= 5 (walk must not pin the write pool)", during)
	}
	t.Logf("NX-0439 green: %d probes completed inside the scan window (max latency %v, ticks %d)",
		during, maxDuring, ticks.Load())
}

// TestInTransactionWalkPinsWritePool 是红形配对(旧仓 N-3 机制,
// ledger §44.1:34,941 项 ≈3.3s 把写事务撑爆):把同一规模、同一节奏
// 的扫描搬进写事务(修复前的生产形态),探针——与绿测完全同构——
// 必须被钉在事务提交之后:单写连接下,扫描期间没有任何写事务能
// 进入。这一对测试钉住机制本身:若未来有人把遍历挪回事务内,
// 绿测立刻变红。
func TestInTransactionWalkPinsWritePool(t *testing.T) {
	db := testutil.OpenControlClone(t)
	ctx := context.Background()
	root := filepath.Join(t.TempDir(), "media")
	buildTree(t, root, testDirs, testFilesPerDir)

	var startedOnce sync.Once
	walkStarted := make(chan struct{})
	var scanDone atomic.Bool

	probeIntent, err := storage.OpenImportIntent(ctx, db, "fslocal", filepath.Join(t.TempDir(), "probe-target"))
	if err != nil {
		t.Fatalf("open probe intent: %v", err)
	}

	walkInside := make(chan error, 1)
	go func() {
		walkInside <- db.Mutate(ctx, func(tx *sql.Tx) error {
			// 修复前形态:遍历(Host I/O)在事务体内。
			count := 0
			walkErr := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
				if err != nil {
					return err
				}
				count++
				startedOnce.Do(func() { close(walkStarted) })
				if count%probeObserveEvery == 0 {
					time.Sleep(probeTickDelay)
				}
				return nil
			})
			if walkErr != nil {
				return walkErr
			}
			scanDone.Store(true)
			_, err := tx.ExecContext(ctx,
				`UPDATE import_intents SET provider = provider WHERE id = ?`, probeIntent.UID)
			return err
		})
	}()

	<-walkStarted
	t0 := time.Now()
	if err := db.Mutate(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx,
			`UPDATE import_intents SET provider = provider WHERE id = ?`, probeIntent.UID)
		return err
	}); err != nil {
		t.Fatalf("probe mutate: %v", err)
	}
	latency := time.Since(t0)

	// 红形核心:扫描在事务内 ⇒ 探针被序列化到扫描结束之后。
	if !scanDone.Load() {
		t.Fatal("probe completed while the in-transaction scan was still running")
	}
	// 扫描的睡眠预算 ≈1021/20*8ms ≈ 410ms:探针自扫描启动起被钉
	// ≥250ms。绿测里同一探针在扫描期间完成(延迟量级只由绿测 t.Logf
	// 记录,不作墙钟断言)——同一注入点,被钉与否即相分离的证明。
	if latency < 250*time.Millisecond {
		t.Fatalf("probe latency with in-transaction scan = %v, want >= 250ms (the write pool must be pinned by the scan)", latency)
	}
	if err := <-walkInside; err != nil {
		t.Fatalf("in-transaction walk mutate: %v", err)
	}
	t.Logf("NX-0439 red shape: probe pinned for %v behind the in-transaction scan", latency)
}

// ---------- 3. 重复导入被挡 + orphan 义务 ----------

func TestDuplicateImportBlocked(t *testing.T) {
	db := testutil.OpenControlClone(t)
	ctx := context.Background()
	root := filepath.Join(t.TempDir(), "media")
	buildTree(t, root, 2, 3)

	p := New(db)
	record, _, err := p.Import(ctx, "media", root)
	if err != nil {
		t.Fatalf("first import: %v", err)
	}

	// 同路径二次导入:typed 拒绝,零落行,树不动。
	_, _, err = p.Import(ctx, "media-2", root)
	if !errs.Is(err, storage.CodeImportBlocked) {
		t.Fatalf("duplicate path import err = %v, want IMPORT_BLOCKED", err)
	}
	var e *errs.Error
	if !asTypedErr(err, &e) || e.Details["reason"] != storage.ReasonAlreadyImported {
		t.Fatalf("duplicate reason = %v, want ALREADY_IMPORTED", err)
	}

	// 同身份换路径(移动/别名):目录对象身份不变,仍是重复导入。
	moved := filepath.Join(t.TempDir(), "renamed-media")
	if err := os.Rename(root, moved); err != nil {
		t.Fatalf("rename tree: %v", err)
	}
	_, _, err = p.Import(ctx, "media-alias", moved)
	if !errs.Is(err, storage.CodeImportBlocked) {
		t.Fatalf("identity-collision import err = %v, want IMPORT_BLOCKED", err)
	}
	if !asTypedErr(err, &e) || e.Details["reason"] != storage.ReasonIdentityAlreadyImported {
		t.Fatalf("identity collision reason = %v, want IDENTITY_ALREADY_IMPORTED", err)
	}
	records, _ := storage.ListImportRecords(ctx, db)
	if len(records) != 1 || records[0].UID != record.UID {
		t.Fatalf("blocked imports changed records: %+v", records)
	}
	// 被挡的 Provider 层尝试都不留悬挂台账:同路径重复在登记门前
	// 就被挡(不产生意图行);同身份撞在 Judge 落账门前(意图被
	// Provider Abandon)。意图台账里没有 OPEN 行。
	intents, err := storage.ListImportIntents(ctx, db)
	if err != nil {
		t.Fatalf("list intents: %v", err)
	}
	if len(intents) != 2 {
		t.Fatalf("intents = %+v, want 2 (settled + abandoned alias)", intents)
	}
	for _, in := range intents {
		if in.State == storage.ImportStateOpen {
			t.Fatalf("blocked import left an open intent: %+v", in)
		}
	}
}

func TestOpenIntentOccupiesPathUntilAbandoned(t *testing.T) {
	db := testutil.OpenControlClone(t)
	ctx := context.Background()
	root := filepath.Join(t.TempDir(), "media")
	buildTree(t, root, 2, 3)

	// 模拟崩溃遗留的 orphan:意图已登记、扫描/结算未发生。
	orphan, err := storage.OpenImportIntent(ctx, db, "fslocal", root)
	if err != nil {
		t.Fatalf("open raw intent: %v", err)
	}
	// orphan(OPEN)占用路径:导入被挡(在途意图有清理义务,新导入
	// 不得顶掉它——"新 UID 不清旧风险")。
	p := New(db)
	_, _, err = p.Import(ctx, "media", root)
	if !errs.Is(err, storage.CodeImportBlocked) {
		t.Fatalf("import over orphan intent err = %v, want IMPORT_BLOCKED", err)
	}
	var e *errs.Error
	if !asTypedErr(err, &e) || e.Details["reason"] != storage.ReasonImportInProgress {
		t.Fatalf("orphan block reason = %v, want IMPORT_IN_PROGRESS", err)
	}

	// 履行清理义务后,同路径导入放行。
	if _, err := storage.AbandonImportIntent(ctx, db, orphan.UID); err != nil {
		t.Fatalf("abandon orphan: %v", err)
	}
	if _, _, err := p.Import(ctx, "media", root); err != nil {
		t.Fatalf("import after cleanup: %v", err)
	}
	records, _ := storage.ListImportRecords(ctx, db)
	if len(records) != 1 {
		t.Fatalf("records = %d, want 1", len(records))
	}
}

// ---------- 4. 发现:只读投影,永不授权 ----------

func TestDiscoverIsReadOnlyProjection(t *testing.T) {
	db := testutil.OpenControlClone(t)
	ctx := context.Background()
	root := filepath.Join(t.TempDir(), "media")
	buildTree(t, root, 2, 3)
	st := lstat(t, root)

	// 结构证明:Discover 不需要控制面——New(nil) 照常工作,零落盘
	// 由类型系统保证(方法不触 p.DB)。
	bare := New(nil)
	cand, err := bare.Discover(ctx, root)
	if err != nil {
		t.Fatalf("discover with nil db: %v", err)
	}
	if cand.Path != filepath.Clean(root) || cand.Name != "media" {
		t.Fatalf("candidate projection: %+v", cand)
	}
	if cand.Device != deviceString(st.Dev) || cand.Inode != st.Ino {
		t.Fatalf("candidate identity = %s:%d, want %s:%d",
			cand.Device, cand.Inode, deviceString(st.Dev), st.Ino)
	}
	if !cand.Mode.IsDir() {
		t.Fatalf("candidate mode = %v, want directory", cand.Mode)
	}

	// 观测证明:真实 DB 上,发现前后三张台账全部零变化(候选呈现
	// 不产生授权:§4.1 发现≠导入≠管理)。
	beforeIntents := countIntents(t, db)
	beforeRecords := countRecords(t, db)
	beforeSpaces := countSpaces(t, db)
	if _, err := New(db).Discover(ctx, root); err != nil {
		t.Fatalf("discover: %v", err)
	}
	if after := countIntents(t, db); after != beforeIntents {
		t.Fatalf("discover wrote intents: %d -> %d", beforeIntents, after)
	}
	if after := countRecords(t, db); after != beforeRecords {
		t.Fatalf("discover wrote records: %d -> %d", beforeRecords, after)
	}
	if after := countSpaces(t, db); after != beforeSpaces {
		t.Fatalf("discover wrote spaces: %d -> %d", beforeSpaces, after)
	}
}

// ---------- 5. 诚实性:拒绝形状与 fail-closed 盘点 ----------

func TestImportTargetValidation(t *testing.T) {
	db := testutil.OpenControlClone(t)
	ctx := context.Background()
	root := filepath.Join(t.TempDir(), "media")
	buildTree(t, root, 2, 3)
	plainFile := filepath.Join(t.TempDir(), "not-a-dir.txt")
	if err := os.WriteFile(plainFile, []byte("x"), 0o644); err != nil {
		t.Fatalf("write file: %v", err)
	}
	linkToDir := filepath.Join(t.TempDir(), "link-to-dir")
	if err := os.Symlink(root, linkToDir); err != nil {
		t.Fatalf("symlink: %v", err)
	}

	p := New(db)
	cases := []struct {
		name string
		arg  string
		code errs.Code
	}{
		{"relative path", "media/inside", errs.CodeSchemaInvalid},
		{"missing directory", filepath.Join(t.TempDir(), "nope"), errs.CodeNotFound},
		{"plain file", plainFile, errs.CodeSchemaInvalid},
		{"symlink to dir (not followed)", linkToDir, errs.CodeSchemaInvalid},
	}
	for _, tc := range cases {
		_, _, err := p.Import(ctx, "x", tc.arg)
		if !errs.Is(err, tc.code) {
			t.Errorf("%s: err = %v, want %s", tc.name, err, tc.code)
		}
	}
	// 全部拒绝零落行。
	if n := countIntents(t, db); n != 0 {
		t.Fatalf("rejected imports left intents: %d", n)
	}
	if n := countRecords(t, db); n != 0 {
		t.Fatalf("rejected imports left records: %d", n)
	}
}

func TestProviderNotAssembled(t *testing.T) {
	p := New(nil)
	if _, _, err := p.Import(context.Background(), "x", "/mnt/data"); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("unassembled import err = %v, want INTERNAL", err)
	}
}

func TestInventoryBudgetFailsClosed(t *testing.T) {
	db := testutil.OpenControlClone(t)
	ctx := context.Background()
	root := filepath.Join(t.TempDir(), "media")
	entries := buildTree(t, root, testDirs, testFilesPerDir) // 1021 entries

	// 预算小于树规模:扫描超预算 → 盘点不完整 → 导入诚实拒绝
	// (OBSERVATION_STALE),零落行,意图被 Abandon(不留悬挂)。
	p := New(db)
	p.MaxEntries = 500
	_, _, err := p.Import(ctx, "media", root)
	if !errs.Is(err, errs.CodeObservationStale) {
		t.Fatalf("over-budget import err = %v, want OBSERVATION_STALE", err)
	}
	if n := countRecords(t, db); n != 0 {
		t.Fatalf("over-budget import left records: %d", n)
	}
	intents, _ := storage.ListImportIntents(ctx, db)
	if len(intents) != 1 || intents[0].State != storage.ImportStateAbandoned {
		t.Fatalf("intents after over-budget import = %+v, want single ABANDONED", intents)
	}

	// 默认预算(65536 > 树规模)下,同一树导入成功——预算超限与
	// 预算内是同一机制的两侧。
	p2 := New(db)
	record, _, err := p2.Import(ctx, "media", root)
	if err != nil {
		t.Fatalf("import with default budget: %v", err)
	}
	if int(record.EntryCount) != entries {
		t.Fatalf("entries = %d, want %d", record.EntryCount, entries)
	}
}

func TestSymlinksAreNotFollowed(t *testing.T) {
	db := testutil.OpenControlClone(t)
	ctx := context.Background()
	root := filepath.Join(t.TempDir(), "media")
	entries := buildTree(t, root, 2, 3) // 2+6+1=9 entries
	outside := filepath.Join(t.TempDir(), "outside")
	if err := os.MkdirAll(outside, 0o755); err != nil {
		t.Fatalf("mkdir outside: %v", err)
	}
	target := filepath.Join(outside, "big.bin")
	if err := os.WriteFile(target, make([]byte, 4096), 0o644); err != nil {
		t.Fatalf("write outside target: %v", err)
	}
	linkDir := filepath.Join(root, "escape")
	if err := os.Symlink(outside, linkDir); err != nil {
		t.Fatalf("symlink dir: %v", err)
	}
	linkFile := filepath.Join(root, "link.bin")
	if err := os.Symlink(target, linkFile); err != nil {
		t.Fatalf("symlink file: %v", err)
	}

	record, _, err := New(db).Import(ctx, "media", root)
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	// 符号链接本身被盘点(它是树里的对象),其目标(目录外)不被
	// 遍历、其字节不计入(旧仓 IO-015:不跟随越界)。
	if record.EntryCount != int64(entries+2) {
		t.Fatalf("entries = %d, want %d (tree + two link entries)", record.EntryCount, entries+2)
	}
	var ownBytes int64
	for _, e := range snapshotTree(t, root) {
		if e.Mode.IsRegular() { // 与 Prepare 同口径:只计常规文件字节
			ownBytes += e.Size
		}
	}
	if record.TotalBytes != ownBytes {
		t.Fatalf("total bytes = %d, want %d (symlink targets must not be walked)", record.TotalBytes, ownBytes)
	}
}

func TestPrepareIsContextInterruptible(t *testing.T) {
	db := testutil.OpenControlClone(t)
	ctx := context.Background()
	root := filepath.Join(t.TempDir(), "media")
	buildTree(t, root, 2, 3)

	// 已取消的 ctx:Prepare 不启动遍历,快照不完整(取消的扫描
	// 证明不了范围,fail closed)。
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	snap, err := New(db).Prepare(canceled, root)
	if err == nil {
		t.Fatal("prepare with cancelled ctx returned nil error")
	}
	if snap.Complete {
		t.Fatal("cancelled prepare claims a complete inventory")
	}
}

// TestPrepareDetectsMidWalkIncarnationSwap 钉住盘点后身份复验(naslo-mv9r):
// 准入→盘点开始的比对(Import 内)只覆盖换身的第一窗口;walk 进行中把
// 目录整体 rename 顶替(同路径新 inode),路径解析跨世代——条目混两代、
// 落账身份与最终 incarnation 不一致。机制:OnWalk 注入点在扫描同
// goroutine 上第一次回调时换身;替换树与原树同构,walk 走完全程(这正
// 是"盘点看似完整"的最危险形态),入口 inode 已换——Prepare 必须在
// walk 结束后补 lstat 复验并以 typed VERSION_CONFLICT
// (DIRECTORY_INCARNATION_CHANGED)拒绝,零落行、意图被 Abandon。
func TestPrepareDetectsMidWalkIncarnationSwap(t *testing.T) {
	db := testutil.OpenControlClone(t)
	ctx := context.Background()
	base := t.TempDir()
	root := filepath.Join(base, "media")
	buildTree(t, root, 2, 50) // 103 entries: swap lands mid-walk deterministically
	// 预建同构替换树(不同 inode,同结构):换身后 walk 按路径继续走完。
	replacement := filepath.Join(base, "replacement")
	buildTree(t, replacement, 2, 50)
	away := filepath.Join(base, "moved-away")

	var swapErr error
	var swapped bool
	p := &Provider{
		DB:           db,
		ObserveEvery: 20,
		OnWalk: func(entriesSoFar int, done bool) {
			if done || swapped {
				return
			}
			swapped = true
			if err := os.Rename(root, away); err != nil {
				swapErr = fmt.Errorf("rename original away: %w", err)
				return
			}
			if err := os.Rename(replacement, root); err != nil {
				swapErr = fmt.Errorf("rename replacement in: %w", err)
			}
		},
	}
	_, _, err := p.Import(ctx, "media", root)
	if swapErr != nil {
		t.Fatalf("swap failed: %v", swapErr)
	}
	if !errs.Is(err, errs.CodeVersionConflict) {
		t.Fatalf("mid-walk incarnation swap err = %v, want VERSION_CONFLICT", err)
	}
	var e *errs.Error
	if !asTypedErr(err, &e) || e.Details["reason"] != "DIRECTORY_INCARNATION_CHANGED" {
		t.Fatalf("swap refusal reason = %+v, want DIRECTORY_INCARNATION_CHANGED", e)
	}
	// 拒绝零落行,意图不留 OPEN(Provider 履行 Abandon 义务)。
	if n := countRecords(t, db); n != 0 {
		t.Fatalf("swapped import left records: %d", n)
	}
	if n := countSpaces(t, db); n != 0 {
		t.Fatalf("swapped import left spaces: %d", n)
	}
	intents, err := storage.ListImportIntents(ctx, db)
	if err != nil {
		t.Fatalf("list intents: %v", err)
	}
	if len(intents) != 1 || intents[0].State != storage.ImportStateAbandoned {
		t.Fatalf("intents after swap = %+v, want single ABANDONED", intents)
	}
}

// ---------- helpers ----------

func asTypedErr(err error, target **errs.Error) bool {
	var e *errs.Error
	if !errors.As(err, &e) {
		return false
	}
	*target = e
	return true
}

func countIntents(t *testing.T, db storage.ControlDB) int {
	t.Helper()
	return countRows(t, db, "import_intents")
}

func countRecords(t *testing.T, db storage.ControlDB) int {
	t.Helper()
	return countRows(t, db, "import_records")
}

func countSpaces(t *testing.T, db storage.ControlDB) int {
	t.Helper()
	return countRows(t, db, "storage_spaces")
}

func countRows(t *testing.T, db storage.ControlDB, table string) int {
	t.Helper()
	allowed := map[string]bool{"import_intents": true, "import_records": true, "storage_spaces": true}
	if !allowed[table] {
		t.Fatalf("countRows: table %q not allowed", table)
	}
	var n int
	// 表名是上面白名单里的固定字面量,不受外部输入影响。
	if err := db.Read(context.Background(), func(q sqlite.Querier) error {
		return q.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM `+table).Scan(&n)
	}); err != nil {
		t.Fatalf("count %s: %v", table, err)
	}
	return n
}
