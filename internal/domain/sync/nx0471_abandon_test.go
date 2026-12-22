package sync

// NX-0471 场景钉测——弃窗临时文件残留(场景自旧仓取证:
// docs/audit/nexora/reports/sync.md §5 故障 3;旧仓钉测
// nx0471_window_abandon_test.go 的窗口 spy + 子进程退出探针手法)。
//
// 现象 → rclone staged 窗口在 SOURCE_UNSTABLE 拒绝路径上被丢弃,进程退出
// 后 TMPDIR 里永久残留 staged 文件。
// 根因 → 端口只给 io.Reader,engine 没有释放职责,依赖 adapter
// finalizer;进程退出不跑 finalizer。
// 修复 → 域级 abandon 协议(try-finally best-effort Closer,幂等);
// 真实适配器侧编译期 var _ io.Closer 钉断言。
// 原则 → 任何「消费者提前放弃」的资源,释放职责必须落在消费者侧且有
// 确定性出口;finalizer 只能是兜底。

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"naslo/internal/sqlite"
)

// ---------------------------------------------------------------------------
// 窗口 spy:按 rel 计数 opened vs abandoned(closed)窗口
// ---------------------------------------------------------------------------

type windowSpy struct {
	opened map[string]int
	closed map[string]int
}

func newWindowSpy() *windowSpy {
	return &windowSpy{opened: map[string]int{}, closed: map[string]int{}}
}

// wire 把 spy 装成 fake transport 的窗口包装。
func (s *windowSpy) wire(ft *fakeTransport) {
	ft.windowWrap = func(rel string, r io.Reader) io.Reader {
		s.opened[rel]++
		return spyWindow{r: r, spy: s, rel: rel}
	}
}

func (s *windowSpy) totalOpened() int {
	n := 0
	for _, v := range s.opened {
		n += v
	}
	return n
}

func (s *windowSpy) totalClosed() int {
	n := 0
	for _, v := range s.closed {
		n += v
	}
	return n
}

// assertEveryWindowAbandoned 失败,除非 spy 看到的每个窗口都被恰好关闭
// 一次。
func (s *windowSpy) assertEveryWindowAbandoned(t *testing.T) {
	t.Helper()
	for rel, opened := range s.opened {
		if closed := s.closed[rel]; closed != opened {
			t.Fatalf("window %q abandoned %d/%d times (the abandon protocol requires exactly one close per opened window)", rel, closed, opened)
		}
	}
	if s.totalClosed() != s.totalOpened() {
		t.Fatalf("closed %d of %d windows", s.totalClosed(), s.totalOpened())
	}
}

type spyWindow struct {
	r   io.Reader
	spy *windowSpy
	rel string
}

func (w spyWindow) Read(p []byte) (int, error) { return w.r.Read(p) }

func (w spyWindow) Close() error {
	w.spy.closed[w.rel]++
	return nil
}

// TestRunAbandonsEveryOpenedWindow:驱动单向 pass 走全部 fail-closed 写
// 形状——pass 打开的窗口在成功路径(被消费)与每条拒绝路径(未被消费)
// 上都被确定性关闭。修前(无 abandon 协议)所有断言红:窗口被丢在地上,
// 等一个进程退出不会跑的 finalizer。
func TestRunAbandonsEveryOpenedWindow(t *testing.T) {
	cases := []struct {
		name  string
		rel   string
		state string
		setup func(f *engineFixture, rel string)
	}{
		{
			name:  "success writes the consumed window",
			rel:   "ok.txt",
			state: RunCompleted,
		},
		{
			name:  "source drift refuses the unconsumed window",
			rel:   "drift.txt",
			state: RunPartial,
			setup: func(f *engineFixture, rel string) {
				f.ft.mutateOnRead[rel] = "moved-content"
			},
		},
		{
			name:  "refused write abandons the unconsumed window",
			rel:   "refused.txt",
			state: RunPartial,
			setup: func(f *engineFixture, rel string) {
				f.ft.writeErr[rel] = errors.New("simulated durable-write fault")
			},
		},
		{
			name:  "destination race abandons the window",
			rel:   "raced.txt",
			state: RunConflicted,
			setup: func(f *engineFixture, rel string) {
				f.ft.occupyOnWrite[rel] = "racer-content"
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newEngineFixture(t)
			spy := newWindowSpy()
			spy.wire(f.ft)
			f.ft.src.put(tc.rel, "content")
			f.ft.src.put("stable.txt", "stable") // 稳定邻居保多 item 路径
			job := f.createJob("abandon", "data", "mirror")
			if tc.setup != nil {
				tc.setup(f, tc.rel)
			}
			res, err := passTransient(t, "RunSync (abandon shape)", func() (RunResult, error) {
				return f.eng.RunSync(context.Background(), job)
			})
			if err != nil {
				t.Fatalf("run: %v", err)
			}
			if res.State != tc.state {
				t.Fatalf("run = %s, want %s", res.State, tc.state)
			}
			if spy.totalOpened() == 0 {
				t.Fatal("harness: the spy saw no window")
			}
			spy.assertEveryWindowAbandoned(t)
		})
	}
}

// ---------------------------------------------------------------------------
// 子进程退出探针:staged 窗口的确定性 abandon 早于进程退出
// ---------------------------------------------------------------------------

// nx0471ProbeEnv 使测试二进制以子进程形态重入(只跑探针腿然后 os.Exit)。
const nx0471ProbeEnv = "NASLO_NX0471_PROBE_DIR"

// nx0471ProbeDBEnv 传递父进程受管的库目录:子进程 os.Exit 不跑 defer/
// finalizer,探针自举库的生命周期必须由父进程 t.TempDir 兜底,否则每跑
// 一次探针就在 /tmp 永久多一个 db+wal+shm 目录(库不是被测对象,被测
// 语义仍是崩溃窗 staged 零残留;naslo-cp3y)。
const nx0471ProbeDBEnv = "NASLO_NX0471_PROBE_DB_DIR"

// TestAbandonedWindowLeavesNoStagedFileAfterProcessExit:abandon 协议下,
// 被引擎放弃的 on-disk 窗口(staged 临时文件的形状)在进程退出之前就
// 从磁盘上消失——finalizer 全程不参与,所以任何退出(崩溃或干净)都不
// 留 staged 残留。探针在真实 os.Exit 的子进程里驱动拒绝路径(os.Exit 不
// 跑 defer/finalizer),父进程断言目录零残留。
func TestAbandonedWindowLeavesNoStagedFileAfterProcessExit(t *testing.T) {
	if dir := os.Getenv(nx0471ProbeEnv); dir != "" {
		nx0471ProbeChild(dir) // 只在子进程里返回不了:内部 os.Exit
		return
	}

	probeDir := t.TempDir()
	dbDir := t.TempDir()

	// 子进程:独立进程自举自己的库与任务;通过 env 传递探针目录与
	// 受管库目录(子进程退出不清理,清理由父进程 t.TempDir 兜底)。
	cmd := exec.Command(os.Args[0], "-test.run", "TestAbandonedWindowLeavesNoStagedFileAfterProcessExit")
	cmd.Env = append(os.Environ(), nx0471ProbeEnv+"="+probeDir, nx0471ProbeDBEnv+"="+dbDir)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("probe child failed: %v\n%s", err, out)
	}

	entries, err := os.ReadDir(probeDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		var names []string
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Fatalf("abandoned staged windows left residue after process exit: %v — "+
			"the deterministic abandon did not run on the refusal path", names)
	}
}

// nx0471ProbeChild 是探针子进程:自举最小引擎,在「写拒绝」路径上打开
// 一个 on-disk 窗口(Close 删除该文件——staged 适配器窗口的形状),然后
// os.Exit。Close 若未在拒绝路径上被引擎调用,文件残留,父进程失败。
func nx0471ProbeChild(dir string) {
	staged := filepath.Join(dir, "staged-part.bin")
	if err := os.WriteFile(staged, []byte("staged-content"), 0o600); err != nil {
		fmt.Fprintf(os.Stderr, "probe: write staged file: %v\n", err)
		os.Exit(1)
	}

	db := bootstrapProbeDB()
	ft := newFakeTransport()
	ft.src.put("a.txt", "alpha")
	// 窗口即磁盘文件:Close 删除它(真实 staged 窗口的生命周期;编译期
	// var _ io.Closer 断言在真实适配器侧)。
	ft.windowWrap = func(rel string, r io.Reader) io.Reader {
		return probeStagedWindow{r: r, path: staged}
	}
	// 拒绝路径:窗口已打开、未被消费,写被拒——abandon 是它唯一的出口。
	// pass 以诚实的 PARTIAL 终结(写失败是 item 事实,不是 pass 错误)。
	ft.writeErr["a.txt"] = errors.New("probe: durable-write refusal")
	eng := NewEngine(EngineDeps{DB: db, Transport: ft})
	store := NewStore(db)
	job, err := store.CreateJob(context.Background(), "", Spec{
		Source:         EndpointRef{StorageUID: "fs-src", Scope: "data"},
		Destination:    EndpointRef{StorageUID: "fs-dst", Scope: "mirror"},
		Direction:      DirectionONE_WAY,
		ConflictPolicy: ConflictFAIL,
		DeletePolicy:   DeleteKEEP_REMOTE,
		FilterRevision: 1,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "probe: create job: %v\n", err)
		os.Exit(1)
	}
	res, err := eng.RunSync(context.Background(), job.UID)
	if err != nil || res.State != RunPartial {
		fmt.Fprintf(os.Stderr, "probe: refused pass = %v/%s, want PARTIAL\n", err, res.State)
		os.Exit(1)
	}
	// os.Exit 不跑 defer,也不跑 finalizer:只有引擎的确定性 abandon
	// 能让磁盘干净。
	os.Exit(0)
}

// bootstrapProbeDB 为子进程自举一个一次性控制库(独立进程,基线克隆
// 不可用:真 bootstrap 毫秒级,探针一次性)。库落在父进程经 env 传入的
// 受管 t.TempDir 里:子进程 os.Exit 不跑 defer,目录清理由父进程兜底,
// 不再向 /tmp 泄漏 naslo-nx0471-probe-* 目录。
func bootstrapProbeDB() *sqlite.DB {
	dir := os.Getenv(nx0471ProbeDBEnv)
	if dir == "" {
		fmt.Fprintf(os.Stderr, "probe: missing %s (the parent test must pass a managed dir)\n", nx0471ProbeDBEnv)
		os.Exit(1)
	}
	db, err := sqlite.Open(sqlite.Config{Path: filepath.Join(dir, "control.db"), Bootstrap: true})
	if err != nil {
		fmt.Fprintf(os.Stderr, "probe: bootstrap db: %v\n", err)
		os.Exit(1)
	}
	return db
}

// probeStagedWindow 是一个 on-disk 窗口:Close 删除 staged 文件。
type probeStagedWindow struct {
	r    io.Reader
	path string
}

func (w probeStagedWindow) Read(p []byte) (int, error) { return w.r.Read(p) }

func (w probeStagedWindow) Close() error {
	return os.Remove(w.path)
}
