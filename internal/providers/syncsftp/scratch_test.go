package syncsftp

// scratch_test.go — naslo-ty9o 的钉测:读窗暂存落数据面 scratch 根 +
// 崩溃遗留的 boot 清点回收。与 vertical_test.go 的分工:本文件用 wire 层
// 脚本服务器(delete_race_test.go 的 fakeDeleteServer,stat/open/read/
// close 子集恰好是读窗状态机的全部需要)在不拨号的客户端上驱动真实窗口
// 创建——「创建窗口后模拟崩溃(不调 Close)」不需要真实进程死亡:SIGKILL
// 留下的世界与「窗口创建成功、Close 永不执行」逐字节相同(NX-0471 的
// 确定性释放只在进程内路径上,这正是票面的缺陷)。

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	domainsync "naslo/internal/domain/sync"
	"naslo/internal/errs"
)

// TestReadRequiresWiredScratch 钉 fail-closed 裁决:未注入 scratch 根的
// transport,Read 一律 typed 拒绝(SCRATCH_NOT_WIRED),且先于任何拨号
// ——端点指向拒连端口也不产生网络动作(拒绝词即证据:拨号失败会是另一
// 个错误)。
func TestReadRequiresWiredScratch(t *testing.T) {
	tr := NewTransport(Registry{"ep": {Host: "127.0.0.1", Port: 1, User: "u"}}, "")
	_, err := tr.Read(context.Background(), domainsync.EndpointSelector{StorageUID: "ep"}, "a.txt")
	if !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("unwired scratch must refuse typed DEPENDENCY_BLOCKED, got %v", err)
	}
	if e, ok := err.(*errs.Error); !ok || e.Details["reason"] != ReasonScratchNotWired {
		t.Fatalf("refusal must carry the wiring fact %s, got %v", ReasonScratchNotWired, err)
	}
}

// TestWindowCrashLeftoverSweptOnBoot 钉票面验收场景①(sftp 侧):真实读窗
// 落 scratch 根、以 windowPrefix 为名;窗口创建成功后不调 Close(崩溃
// 形状),boot 清点按前缀+属主回收,无残留;非本前缀/非常规文件/属主
// 不明的条目不在清点面内,原样存活。
func TestWindowCrashLeftoverSweptOnBoot(t *testing.T) {
	scratch := t.TempDir()
	srv := &fakeDeleteServer{files: map[string]string{"/src/a.txt": "hello-window-bytes"}}
	client := startFakeDeleteServer(t, srv)
	tr := NewTransport(Registry{}, scratch)

	// 真实窗口创建路径(readStagedWindow,Read 的会话内状态机):
	// wire 层客户端上单趟落盘,窗口文件此刻必须已落在 scratch 根下。
	window, err := tr.readStagedWindow(client, "/src", "", "a.txt")
	if err != nil {
		t.Fatalf("readStagedWindow: %v", err)
	}
	if window.Digest == "" || window.Size != int64(len("hello-window-bytes")) {
		t.Fatalf("window identity = %+v", window)
	}
	// 模拟崩溃:窗口已被创建,Close 永不执行(不消费、不放弃)。
	entries, err := os.ReadDir(scratch)
	if err != nil {
		t.Fatal(err)
	}
	leftover := ""
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), windowPrefix) {
			leftover = filepath.Join(scratch, e.Name())
		}
	}
	if leftover == "" {
		t.Fatalf("the crash shape requires a %s* leftover under the scratch root, got %v", windowPrefix, entries)
	}
	if !strings.HasPrefix(filepath.Base(leftover), windowPrefix) || filepath.Dir(leftover) != scratch {
		t.Fatalf("window landed at %s, want directly under %s with prefix %s", leftover, scratch, windowPrefix)
	}

	// 清点面纪律的对照物:同根下的无辜文件/异形条目不归本清点。
	keeper := filepath.Join(scratch, "naslo-other-file")
	if err := os.WriteFile(keeper, []byte("stay"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(scratch, windowPrefix+"not-a-file"), 0o700); err != nil {
		t.Fatal(err)
	}

	removed, err := SweepScratchWindows(scratch)
	if err != nil {
		t.Fatalf("SweepScratchWindows: %v", err)
	}
	if removed != 1 {
		t.Fatalf("sweep removed %d entries, want exactly the one window leftover", removed)
	}
	if _, err := os.Lstat(leftover); !os.IsNotExist(err) {
		t.Fatalf("window leftover survived the boot sweep: %v", err)
	}
	if _, err := os.Lstat(keeper); err != nil {
		t.Fatalf("unrelated file must survive the sweep: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(scratch, windowPrefix+"not-a-file")); err != nil {
		t.Fatalf("non-regular entry with the prefix is not sweep material and must stay: %v", err)
	}
}

// TestSweepScratchRequiresRoot 钉空根的 typed 拒绝:清点入口不接受未接线
// 的空 scratch 根(装配 bug,不是空答案)。
func TestSweepScratchRequiresRoot(t *testing.T) {
	if _, err := SweepScratchWindows(""); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("empty scratch root must refuse typed SCHEMA_INVALID, got %v", err)
	}
}
