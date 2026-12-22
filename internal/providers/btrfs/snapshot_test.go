package btrfs

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	storage "naslo/internal/domain/storage"
	"naslo/internal/errs"
	"naslo/internal/executil"
)

// ---- 词形钉(discipline 9):解析器只吃实机捕获的 testdata 逐字 ----

// TestParseSubvolumeListSnapsGolden 用实机捕获全文喂解析器(含章节散文
// 行——解析器必须只认 ID 行,散文绝不伪造条目):
// testdata/btrfs-subvol-list-snaps.txt(2026-10-08 特权容器 root,
// btrfs-progs v7.1,回环盘实建)。
func TestParseSubvolumeListSnapsGolden(t *testing.T) {
	raw := golden(t, "btrfs-subvol-list-snaps.txt")
	rep := ParseSubvolumeListSnaps(raw)
	// 全文按逐字捕获裁剪:6 行 ID(多 RUN 章节重复同形);行数漂移 =
	// 词形漂移,红。
	if len(rep.Rows) != 6 {
		t.Fatalf("subvolumes = %d, want 6 (testdata 逐字): %+v", len(rep.Rows), rep.Rows)
	}
	if rep.MalformedN != 0 {
		t.Fatalf("pinned sample must carry no malformed rows, got %d", rep.MalformedN)
	}
	first := rep.Rows[0]
	if first.ID != 256 || first.Path != "snapshot/snap-001" {
		t.Fatalf("first = %+v", first)
	}
	// otime 是节点本地墙钟(无时区词;Arch v7.1 容器 TZ=UTC 与 Debian
	// v6.14 节点 TZ=+0800 同词形,VM 腿 2026-10-08 逐字钉死本地性)——
	// 按进程本地时区读入再归一 UTC:同一 wall clock 在任何时区的测试
	// 进程里都还原同一「本地语义」,断言随进程时区换算(钉语义不钉墙钟)。
	want := time.Date(2026, 10, 7, 17, 9, 0, 0, time.Local).UTC()
	if !first.CreatedAt.Equal(want) {
		t.Fatalf("otime = %v, want %v (local-wall-clock semantics)", first.CreatedAt, want)
	}
	second := rep.Rows[2]
	if second.ID != 257 || second.Path != "snapshot/snap-002" {
		t.Fatalf("second = %+v", second)
	}
}

// TestParseSubvolumeListSnapsEmpty 空集 rc=0 空输出 = 合法空历史。
func TestParseSubvolumeListSnapsEmpty(t *testing.T) {
	if rep := ParseSubvolumeListSnaps(""); len(rep.Rows) != 0 || rep.MalformedN != 0 {
		t.Fatalf("empty output must parse to zero entries and zero malformed, got %+v", rep)
	}
}

// TestParseSubvolumeListSnapsMalformed 钉 naslo-i5vt 的解析器面:声称
// ID 行词形而解不出承诺形状的行计入 MalformedN(不静默丢弃);无关
// 散文行照旧跳过。
func TestParseSubvolumeListSnapsMalformed(t *testing.T) {
	rep := ParseSubvolumeListSnaps("ID notanumber gen 9 cgen 9 top level 5 otime 2026-10-07 17:09:00 path snapshot/x\n" +
		"some prose line the tool prints around the table\n" +
		"ID 257 gen 9 cgen 9 top level 5 otime 2026-10-07 17:09:00\n" +
		"ID 256 gen 9 cgen 9 top level 5 otime 2026-10-07 17:09:00 path snapshot/snap-001\n")
	if rep.MalformedN != 2 {
		t.Fatalf("malformed = %d, want 2 (non-integer ID + missing path)", rep.MalformedN)
	}
	if len(rep.Rows) != 1 || rep.Rows[0].ID != 256 || rep.Rows[0].Path != "snapshot/snap-001" {
		t.Fatalf("parseable rows = %+v, want only the well-formed one", rep.Rows)
	}
}

// TestParseSubvolumeShowForms 旗标词形:顶层 "-" = 可写;快照
// "readonly" = 只读(实机全文逐字裁剪,
// testdata/btrfs-subvol-show.txt)。
func TestParseSubvolumeShowForms(t *testing.T) {
	topLevel := "/" + "\n" +
		"\tName: \t\t\t<FS_TREE>\n" +
		"\tUUID: \t\t\t41b8fac3-a4be-4c33-aee0-91ff26946ff6\n" +
		"\tParent UUID: \t\t-\n" +
		"\tCreation time: \t\t2026-10-07 17:09:00 +0000\n" +
		"\tSubvolume ID: \t\t5\n" +
		"\tFlags: \t\t\t-\n" +
		"\tQuota group:\t\tn/a\n"
	if ParseSubvolumeShow(topLevel).ReadOnly {
		t.Fatal("top-level subvolume (Flags: -) must not read as readonly")
	}
	roSnap := "snapshot/snap-001" + "\n" +
		"\tName: \t\t\tsnap-001\n" +
		"\tUUID: \t\t\t2520a41d-d949-eb43-9c69-cfae5bee2219\n" +
		"\tParent UUID: \t\t41b8fac3-a4be-4c33-aee0-91ff26946ff6\n" +
		"\tSubvolume ID: \t\t256\n" +
		"\tFlags: \t\t\treadonly\n" +
		"\tQuota group:\t\tn/a\n"
	if !ParseSubvolumeShow(roSnap).ReadOnly {
		t.Fatal("readonly snapshot must read as readonly")
	}
	if ParseSubvolumeShow("no flags line at all").ReadOnly {
		t.Fatal("absent Flags line must not read as readonly")
	}
	// testdata 携带两类可观察拒绝词形(纪律 9 逐字在案)。
	raw := golden(t, "btrfs-subvol-show.txt")
	for _, want := range []string{
		"ERROR: Not a Btrfs subvolume: Invalid argument",
		"ERROR: not a btrfs filesystem: /tmp/notbtrfs",
	} {
		if !strings.Contains(raw, want) {
			t.Fatalf("testdata must carry the pinned refusal form verbatim: %s", want)
		}
	}
}

// TestSnapshotCreateForms 创建词形:成功回执与确定性拒绝逐字在案
// (testdata/btrfs-snapshot-create.txt)。
func TestSnapshotCreateForms(t *testing.T) {
	raw := golden(t, "btrfs-snapshot-create.txt")
	for _, want := range []string{
		"Create readonly snapshot of '/mnt/bt' in '/mnt/bt/snapshot/snap-001'",
		"ERROR: Not a Btrfs subvolume: Invalid argument",
		"ERROR: Could not create subvolume: Read-only file system",
		"ERROR: Could not open: No such file or directory",
		"Read-only file system",
	} {
		if !strings.Contains(raw, want) {
			t.Fatalf("testdata must carry the pinned form verbatim: %s", want)
		}
	}
}

// ---- argv 白名单钉:恰为 [subvolume snapshot -r <src> <dst>] ----

func TestSnapshotArgvPolicy(t *testing.T) {
	const src = "/mnt/bt"
	const dst = "/mnt/bt/snapshot/snap-001"
	good := []string{"subvolume", "snapshot", "-r", src, dst}
	if err := validateSnapshotArgs(good); err != nil {
		t.Fatalf("policy rejected its own product form: %v", err)
	}
	for _, bad := range [][]string{
		{"subvolume", "snapshot", src, dst},                                   // 可写快照词形不可表达
		{"subvolume", "snapshot", "-r", "-p", src, dst},                       // 额外旗标不可表达
		{"subvolume", "snapshot", "-r", src},                                  // 缺 dst
		{"subvolume", "snapshot", "-r", src, dst, "extra"},                    // 多余参数
		{"subvolume", "list", "-s", src, dst},                                 // 错动词
		{"subvolume", "snapshot", "-r", "rel/path", dst},                      // 源必须绝对
		{"subvolume", "snapshot", "-r", src, "rel/dst"},                       // 目标必须绝对
		{"subvolume", "snapshot", "-r", "", dst},                              // 空路径
		{"subvolume", "snapshot", "-r", src, "/a\x00b"},                       // 控制字符
		{"subvolume", "snapshot", "-r", "/" + strings.Repeat("x", 4097), dst}, // 预算
	} {
		if err := validateSnapshotArgs(bad); err == nil {
			t.Fatalf("policy accepted %q", bad)
		}
	}
	// 注册表中的类就是这套策略(命令类即契约;工具在册时)。
	RegisterSnapshotClasses(DefaultTools())
	if c, ok := executil.Lookup(ClassSubvolSnapshot); ok {
		if err := c.Args(good); err != nil {
			t.Fatalf("registered class rejected the product form: %v", err)
		}
		if c.CancelSafe {
			t.Fatal("snapshot create must not be cancel-safe (killed create is unprovable)")
		}
		if err := c.Args([]string{"subvolume", "snapshot", src, dst}); err == nil {
			t.Fatal("registered class accepted a writable-snapshot form")
		}
	}
	if c, ok := executil.Lookup(ClassSubvolListSnaps); ok {
		if !c.CancelSafe {
			t.Fatal("snapshot list is a read-only class and must be cancel-safe")
		}
		if err := c.Args([]string{"subvolume", "list", "-s", "/mnt/bt"}); err != nil {
			t.Fatalf("list -s class rejected the product form: %v", err)
		}
	}
	if c, ok := executil.Lookup(ClassSubvolShow); ok {
		if !c.CancelSafe {
			t.Fatal("subvolume show is a read-only class and must be cancel-safe")
		}
	}
}

// ---- 三态钉:非零退出/被杀/读回认账的折叠 ----

func TestSnapshotCreateThreeState(t *testing.T) {
	// 确定性拒绝:非零退出 = DEPENDENCY_BLOCKED(stderr 首行逐字)。
	run := cmdRunner(func(_ context.Context, _ string, _ []string) (executil.Result, error) {
		return executil.Result{ExitCode: 1,
				Stderr: []byte("ERROR: Not a Btrfs subvolume: Invalid argument\n")},
			nil
	})
	err := SnapshotCreate(context.Background(), run, "/mnt/bt", "/mnt/bt/snapshot/x")
	var e *errs.Error
	if !errors.As(err, &e) || e.Code != errs.CodeDependencyBlocked {
		t.Fatalf("err = %v, want DEPENDENCY_BLOCKED", err)
	}
	if !strings.Contains(e.Message, "Not a Btrfs subvolume: Invalid argument") {
		t.Fatalf("stderr first line must travel verbatim, got %q", e.Message)
	}
	// 被杀(exec 层 EXEC_UNCERTAIN):原样上抛,本面绝不折叠。
	killed := errs.E(executil.CodeUncertain, "exec killed")
	run2 := cmdRunner(func(_ context.Context, _ string, _ []string) (executil.Result, error) {
		return executil.Result{}, killed
	})
	err = SnapshotCreate(context.Background(), run2, "/mnt/bt", "/mnt/bt/snapshot/x")
	if !errors.Is(err, killed) {
		t.Fatalf("killed create must pass the typed exec error through, got %v", err)
	}
	// exit 0:安静回执不自证创建(结算在读回),返回 nil。
	run3 := cmdRunner(func(_ context.Context, _ string, _ []string) (executil.Result, error) {
		return executil.Result{ExitCode: 0,
			Stdout: []byte("Create readonly snapshot of '/mnt/bt' in '/mnt/bt/snapshot/x'")}, nil
	})
	if err := SnapshotCreate(context.Background(), run3, "/mnt/bt", "/mnt/bt/snapshot/x"); err != nil {
		t.Fatalf("exit 0 create = %v", err)
	}
}

// ---- 命令缝(storage.SpaceSnapshotBackend)的映射钉 ----

func TestSnapshotBackendShowMapping(t *testing.T) {
	b := SnapshotBackend{
		show: func(_ context.Context, _ string) (string, int, error) {
			return "\tFlags: \t\t\treadonly\n", 0, nil
		},
	}
	info, err := b.Show(context.Background(), "/mnt/bt")
	if err != nil || !info.Exists || !info.ReadOnly {
		t.Fatalf("Show = %+v, %v; want exists+readonly", info, err)
	}
	b2 := SnapshotBackend{
		show: func(_ context.Context, _ string) (string, int, error) {
			return "", 1, nil // rc=1 = 可观察裁决:不是 subvolume
		},
	}
	info, err = b2.Show(context.Background(), "/mnt/bt/docs")
	if err != nil || info.Exists {
		t.Fatalf("rc=1 must be an Exists=false verdict, got %+v, %v", info, err)
	}
	boom := errors.New("spawn refused")
	b3 := SnapshotBackend{show: func(_ context.Context, _ string) (string, int, error) {
		return "", 0, boom
	}}
	if _, err := b3.Show(context.Background(), "/mnt/bt"); !errors.Is(err, boom) {
		t.Fatalf("observation failure must travel, got %v", err)
	}
}

func TestSnapshotBackendListMapping(t *testing.T) {
	b := SnapshotBackend{
		list: func(_ context.Context, _ string) (string, error) {
			return "ID 256 gen 9 cgen 9 top level 5 otime 2026-10-07 17:09:00 path snapshot/snap-001\n", nil
		},
	}
	subs, err := b.ListSnapshotSubvolumes(context.Background(), "/mnt/bt")
	if err != nil || len(subs) != 1 {
		t.Fatalf("ListSnapshotSubvolumes = %+v, %v", subs, err)
	}
	if subs[0].Name != "snap-001" || subs[0].RelPath != "snapshot/snap-001" {
		t.Fatalf("name extraction = %+v", subs[0])
	}
	if !subs[0].CreatedAt.Equal(time.Date(2026, 10, 7, 17, 9, 0, 0, time.Local).UTC()) {
		t.Fatalf("CreatedAt = %v (local-wall-clock semantics)", subs[0].CreatedAt)
	}
	// 空集 = 空 slice(合法空历史)。
	b2 := SnapshotBackend{list: func(_ context.Context, _ string) (string, error) { return "", nil }}
	subs, err = b2.ListSnapshotSubvolumes(context.Background(), "/mnt/bt")
	if err != nil || len(subs) != 0 {
		t.Fatalf("empty history = %+v, %v", subs, err)
	}
}

// 编译期缝钉:生产后端满足 storage 域端口,端口改形编译即红。
var _ storage.SpaceSnapshotBackend = SnapshotBackend{}

// TestSnapshotBackendListMalformedFailsClosed 钉 naslo-i5vt:快照列表里的
// 词形漂移行(ID 列解不出承诺形状)绝不呈现为完整空集——「没解出来的
// 部分」不是「无快照」的事实,typed 观察不完整(OBSERVATION_STALE),
// fail-closed。
func TestSnapshotBackendListMalformedFailsClosed(t *testing.T) {
	cases := []struct {
		name string
		raw  string
	}{
		{
			name: "non-integer ID claims the row shape",
			raw:  "ID notanumber gen 9 cgen 9 top level 5 otime 2026-10-07 17:09:00 path snapshot/drift\n",
		},
		{
			name: "row shape without a path token",
			raw:  "ID 257 gen 9 cgen 9 top level 5 otime 2026-10-07 17:09:00\n",
		},
		{
			name: "drift line next to a parseable one",
			raw: "ID 256 gen 9 cgen 9 top level 5 otime 2026-10-07 17:09:00 path snapshot/snap-001\n" +
				"ID oops gen 9 cgen 9 top level 5 otime 2026-10-07 17:09:00 path snapshot/drift\n",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			b := SnapshotBackend{
				list: func(_ context.Context, _ string) (string, error) { return tc.raw, nil },
			}
			subs, err := b.ListSnapshotSubvolumes(context.Background(), "/mnt/bt")
			var e *errs.Error
			if !errors.As(err, &e) || e.Code != errs.CodeObservationStale {
				t.Fatalf("err = %v, want typed OBSERVATION_STALE (a drifted row must not read as a complete history, got %+v)", err, subs)
			}
		})
	}
}
