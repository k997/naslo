package storage

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/executil"
	"naslo/internal/sqlite"
)

// snapshotBackendFake 是 SpaceSnapshotBackend 的测试替身(词形与三态
// 钉在 providers/btrfs;本文件钉域引擎的裁决/读回/命名空间语义)。
type snapshotBackendFake struct {
	showPath func(path string) (SnapshotSubvolumeInfo, error)
	list     func(root string) ([]SnapshotSubvolume, error)
	create   func(src, dst string) error
}

func (f snapshotBackendFake) Show(_ context.Context, path string) (SnapshotSubvolumeInfo, error) {
	return f.showPath(path)
}

func (f snapshotBackendFake) ListSnapshotSubvolumes(_ context.Context, root string) ([]SnapshotSubvolume, error) {
	return f.list(root)
}

func (f snapshotBackendFake) CreateSnapshotSubvolume(_ context.Context, src, dst string) error {
	return f.create(src, dst)
}

// mustBtrfsSpace 建一个 Managed btrfs 空间(绑定路径=真实临时目录,
// 引擎的读面/命名空间在其上真实读)。
func mustBtrfsSpace(t *testing.T, db *sqlite.DB, mountRoot string) string {
	t.Helper()
	ctx := context.Background()
	s, err := CreateSpace(ctx, db, SpaceSpec{Name: "snap-" + filepath.Base(mountRoot)})
	if err != nil {
		t.Fatalf("create space: %v", err)
	}
	if _, err := AdoptSpace(ctx, db, s.UID, s.EntityVersion, BindingSpec{
		Provider: BackendBtrfs, FsUUID: "3f0fa9c9-test", Path: mountRoot,
	}); err != nil {
		t.Fatalf("adopt space: %v", err)
	}
	return s.UID
}

// newSnapshotEngine 构造被测引擎与其空间(btrfs 绑定 + 真实挂载根目录)。
// 替手默认形态=内核语义的最小模拟:create 在真实临时目录落命名空间条目
// (dst 子卷),list 读回真实目录,show 报 -r 语义的只读旗标——读回认账
// 链在替手上也必须真实走通,替手不冒充回执。
func newSnapshotEngine(t *testing.T, mutate ...func(*snapshotBackendFake)) (*SpaceSnapshotEngine, string, string) {
	t.Helper()
	db := mustOpenDB(t)
	root := t.TempDir()
	uid := mustBtrfsSpace(t, db, root)
	backend := snapshotBackendFake{
		showPath: func(string) (SnapshotSubvolumeInfo, error) {
			return SnapshotSubvolumeInfo{Exists: true, ReadOnly: true}, nil
		},
		list: func(root string) ([]SnapshotSubvolume, error) {
			entries, err := os.ReadDir(filepath.Join(root, SnapshotNamespace))
			if errors.Is(err, os.ErrNotExist) {
				return nil, nil
			}
			if err != nil {
				return nil, err
			}
			out := make([]SnapshotSubvolume, 0, len(entries))
			for _, d := range entries {
				out = append(out, SnapshotSubvolume{
					Name: d.Name(), RelPath: SnapshotNamespace + "/" + d.Name(),
				})
			}
			return out, nil
		},
		create: func(src, dst string) error {
			// 替身模拟内核词形:dst 建成普通目录(读面照实工作)。
			return os.MkdirAll(dst, 0o755)
		},
	}
	for _, m := range mutate {
		m(&backend)
	}
	eng, err := NewSpaceSnapshotEngine(db, backend)
	if err != nil {
		t.Fatalf("new engine: %v", err)
	}
	return eng, uid, root
}

// TestSnapshotProbeVerdicts 探测裁决逐词:每个真实约束一个词(文件头
// 词表);探测失败与裁决缺席两态分明。
func TestSnapshotProbeVerdicts(t *testing.T) {
	ctx := context.Background()
	db := mustOpenDB(t)
	eng, err := NewSpaceSnapshotEngine(db, snapshotBackendFake{
		showPath: func(string) (SnapshotSubvolumeInfo, error) {
			return SnapshotSubvolumeInfo{Exists: true}, nil
		},
		list:   func(string) ([]SnapshotSubvolume, error) { return nil, nil },
		create: func(_, _ string) error { return nil },
	})
	if err != nil {
		t.Fatalf("new engine: %v", err)
	}

	// 未绑定空间 = SPACE_BINDING_ABSENT(能力缺席的可观察事实,不是
	// 探测失败)。
	support, err := eng.ProbeSnapshotSupport(ctx, "sp-unbound")
	if err != nil || support.Supported || support.Reason != ReasonSnapshotSpaceUnbound {
		t.Fatalf("unbound = %+v, %v", support, err)
	}

	// 非 btrfs 绑定 = 不支持、空 reason(消费域回填其后端缺省词)。
	s2, err := CreateSpace(ctx, db, SpaceSpec{Name: "ext4box"})
	if err != nil {
		t.Fatalf("create space: %v", err)
	}
	if _, err := AdoptSpace(ctx, db, s2.UID, s2.EntityVersion, BindingSpec{
		Provider: "ext4", FsUUID: "aaaa-test", Path: t.TempDir(),
	}); err != nil {
		t.Fatalf("adopt: %v", err)
	}
	support, err = eng.ProbeSnapshotSupport(ctx, s2.UID)
	if err != nil || support.Supported || support.Reason != "" {
		t.Fatalf("non-btrfs = %+v, %v (reason must stay empty for the consumer's default word)", support, err)
	}

	// 支持态:btrfs 绑定 + 存在 + show 在册。
	uid, _ := func() (string, string) {
		root := t.TempDir()
		return mustBtrfsSpace(t, db, root), root
	}()
	support, err = eng.ProbeSnapshotSupport(ctx, uid)
	if err != nil || !support.Supported {
		t.Fatalf("supported space = %+v, %v", support, err)
	}

	// 绑定路径缺席 = SPACE_PATH_ABSENT。
	uid2 := mustBtrfsSpace(t, db, filepath.Join(t.TempDir(), "gone"))
	support, err = eng.ProbeSnapshotSupport(ctx, uid2)
	if err != nil || support.Supported || support.Reason != ReasonSnapshotSpacePathAbsent {
		t.Fatalf("absent path = %+v, %v", support, err)
	}

	// show 裁决:普通目录(不可快照)与不在 btrfs 上(未挂载)。
	uid3, _ := func() (string, string) {
		root := t.TempDir()
		return mustBtrfsSpace(t, db, root), root
	}()
	eng3, err := NewSpaceSnapshotEngine(db, snapshotBackendFake{
		showPath: func(string) (SnapshotSubvolumeInfo, error) {
			return SnapshotSubvolumeInfo{Exists: false, Reason: ReasonSnapshotNotSubvolume}, nil
		},
		list:   func(string) ([]SnapshotSubvolume, error) { return nil, nil },
		create: func(_, _ string) error { return nil },
	})
	if err != nil {
		t.Fatalf("new engine: %v", err)
	}
	support, err = eng3.ProbeSnapshotSupport(ctx, uid3)
	if err != nil || support.Supported || support.Reason != ReasonSnapshotNotSubvolume {
		t.Fatalf("plain dir = %+v, %v", support, err)
	}
	eng4, err := NewSpaceSnapshotEngine(db, snapshotBackendFake{
		showPath: func(string) (SnapshotSubvolumeInfo, error) {
			return SnapshotSubvolumeInfo{Exists: false, Reason: ReasonSnapshotNotBtrfs}, nil
		},
		list:   func(string) ([]SnapshotSubvolume, error) { return nil, nil },
		create: func(_, _ string) error { return nil },
	})
	if err != nil {
		t.Fatalf("new engine: %v", err)
	}
	support, err = eng4.ProbeSnapshotSupport(ctx, uid3)
	if err != nil || support.Supported || support.Reason != ReasonSnapshotNotBtrfs {
		t.Fatalf("not-btrfs = %+v, %v", support, err)
	}

	// 只读子卷 = SPACE_MOUNT_READ_ONLY(创建要向空间写目标)。
	eng5, err := NewSpaceSnapshotEngine(db, snapshotBackendFake{
		showPath: func(string) (SnapshotSubvolumeInfo, error) {
			return SnapshotSubvolumeInfo{Exists: true, ReadOnly: true}, nil
		},
		list:   func(string) ([]SnapshotSubvolume, error) { return nil, nil },
		create: func(_, _ string) error { return nil },
	})
	if err != nil {
		t.Fatalf("new engine: %v", err)
	}
	support, err = eng5.ProbeSnapshotSupport(ctx, uid)
	if err != nil || support.Supported || support.Reason != ReasonSnapshotSpaceReadOnly {
		t.Fatalf("readonly = %+v, %v", support, err)
	}

	// 工具缺席(EXEC_CLASS_UNREGISTERED)= 诚实缺席词,不是探测失败。
	eng6, err := NewSpaceSnapshotEngine(db, snapshotBackendFake{
		showPath: func(string) (SnapshotSubvolumeInfo, error) {
			return SnapshotSubvolumeInfo{}, errs.E(executil.CodeClassUnregistered,
				"no class registered")
		},
		list:   func(string) ([]SnapshotSubvolume, error) { return nil, nil },
		create: func(_, _ string) error { return nil },
	})
	if err != nil {
		t.Fatalf("new engine: %v", err)
	}
	support, err = eng6.ProbeSnapshotSupport(ctx, uid)
	if err != nil || support.Supported || support.Reason != ReasonSnapshotToolsAbsent {
		t.Fatalf("tools absent = %+v, %v", support, err)
	}

	// 其余观察失败 = 探测失败(不可观察≠不支持),原样上抛。
	eng7, err := NewSpaceSnapshotEngine(db, snapshotBackendFake{
		showPath: func(string) (SnapshotSubvolumeInfo, error) {
			return SnapshotSubvolumeInfo{}, errors.New("spawn failed")
		},
		list:   func(string) ([]SnapshotSubvolume, error) { return nil, nil },
		create: func(_, _ string) error { return nil },
	})
	if err != nil {
		t.Fatalf("new engine: %v", err)
	}
	if _, err := eng7.ProbeSnapshotSupport(ctx, uid); err == nil {
		t.Fatal("probe failure must surface as an error, never as unsupported")
	}

	// 无 backend = 构造期拒绝。
	if _, err := NewSpaceSnapshotEngine(db, nil); err == nil {
		t.Fatal("nil backend must be a construction refusal")
	}
}

// TestSnapshotCreateReadback 创建链:entry 来自事后重列 + 只读旗标复核
// (写后必观察);读回证明不了 = OPERATION_UNCERTAIN。
func TestSnapshotCreateReadback(t *testing.T) {
	ctx := context.Background()
	eng, uid, root := newSnapshotEngine(t)
	fixed := time.Date(2026, 10, 8, 1, 40, 0, 0, time.UTC)
	eng.now = func() time.Time { return fixed }

	var e *errs.Error
	entry, err := eng.CreateSnapshot(ctx, uid)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if !strings.HasPrefix(entry.Name, "snap-20261008T014000-") {
		t.Fatalf("snapshot name = %q", entry.Name)
	}
	if _, err := os.Stat(filepath.Join(root, SnapshotNamespace, entry.Name)); err != nil {
		t.Fatalf("snapshot namespace entry: %v", err)
	}
	// 读回认账缺席腿:重列不认账 = OPERATION_UNCERTAIN(结果不明,先
	// 重观察,永不盲重试)——安静回执绝不自证创建。
	engMissing, uidM, _ := newSnapshotEngine(t, func(f *snapshotBackendFake) {
		f.create = func(string, string) error { return nil } // 安静回执,世界没动
	})
	engMissing.now = eng.now
	if _, err := engMissing.CreateSnapshot(ctx, uidM); !errors.As(err, &e) || e.Code != errs.CodeOperationUncertain {
		t.Fatalf("missing read-back err = %v, want OPERATION_UNCERTAIN", err)
	}
	// 只读旗标缺席腿:show 说可写 = 未证明只读语义,UNCERTAIN。
	engWritable, uidW, _ := newSnapshotEngine(t, func(f *snapshotBackendFake) {
		f.showPath = func(string) (SnapshotSubvolumeInfo, error) {
			return SnapshotSubvolumeInfo{Exists: true, ReadOnly: false}, nil
		}
	})
	engWritable.now = eng.now
	if _, err := engWritable.CreateSnapshot(ctx, uidW); !errors.As(err, &e) || e.Code != errs.CodeOperationUncertain {
		t.Fatalf("writable read-back err = %v, want OPERATION_UNCERTAIN", err)
	}
	// 确定性拒绝腿:内核词形(同名冲突 EROFS)逐字透传为
	// DEPENDENCY_BLOCKED,绝不重试。
	engDenied, uidD, _ := newSnapshotEngine(t, func(f *snapshotBackendFake) {
		f.create = func(string, string) error {
			return errs.E(errs.CodeDependencyBlocked,
				"btrfs: btrfs.subvolume.snapshot exited 1: ERROR: Could not create subvolume: Read-only file system",
				"class", "btrfs.subvolume.snapshot")
		}
	})
	if _, err := engDenied.CreateSnapshot(ctx, uidD); !errors.As(err, &e) || e.Code != errs.CodeDependencyBlocked {
		t.Fatalf("denied create err = %v, want DEPENDENCY_BLOCKED", err)
	}
	// 被杀腿:EXEC_UNCERTAIN 原样上抛(适配层包 ErrUncertain;域引擎
	// 不折叠可用性词)。
	engKilled, uidK, _ := newSnapshotEngine(t, func(f *snapshotBackendFake) {
		f.create = func(string, string) error {
			return errs.E(executil.CodeUncertain, "exec killed")
		}
	})
	if _, err := engKilled.CreateSnapshot(ctx, uidK); !errors.As(err, &e) || e.Code != executil.CodeUncertain {
		t.Fatalf("killed create err = %v, want EXEC_UNCERTAIN passthrough", err)
	}
	// 命名空间目录不可建 = DEPENDENCY_BLOCKED(只读空间的诚实回答)。
	engRO, uidRO, rootRO := newSnapshotEngine(t)
	if err := os.Chmod(rootRO, 0o555); err != nil {
		t.Fatalf("chmod: %v", err)
	}
	t.Cleanup(func() { _ = os.Chmod(rootRO, 0o755) })
	if _, err := engRO.CreateSnapshot(ctx, uidRO); !errors.As(err, &e) || e.Code != errs.CodeDependencyBlocked {
		t.Fatalf("read-only space create err = %v, want DEPENDENCY_BLOCKED", err)
	}
}

// TestSnapshotListNamespaceAndOrder 列表:命名空间过滤(命名空间外的
// 快照子卷不是本产品的快照)+ 时间序;空历史 = 空 slice 不是错误。
func TestSnapshotListNamespaceAndOrder(t *testing.T) {
	ctx := context.Background()
	eng, uid, _ := newSnapshotEngine(t, func(f *snapshotBackendFake) {
		f.list = func(string) ([]SnapshotSubvolume, error) {
			return []SnapshotSubvolume{
				{Name: "sv0", RelPath: "sv0", CreatedAt: time.Date(2026, 10, 7, 0, 0, 0, 0, time.UTC)},
				{Name: "snap-b", RelPath: SnapshotNamespace + "/snap-b", CreatedAt: time.Date(2026, 10, 8, 2, 0, 0, 0, time.UTC)},
				{Name: "snap-a", RelPath: SnapshotNamespace + "/snap-a", CreatedAt: time.Date(2026, 10, 8, 1, 0, 0, 0, time.UTC)},
				{Name: "notours", RelPath: "other/notours", CreatedAt: time.Date(2026, 10, 8, 3, 0, 0, 0, time.UTC)},
				{Name: "nomtime", RelPath: SnapshotNamespace + "/nomtime", CreatedAt: time.Time{}},
			}, nil
		}
	})
	entries, err := eng.ListSnapshots(ctx, uid)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(entries) != 3 {
		t.Fatalf("entries = %+v (namespace filter must keep 3)", entries)
	}
	// 零值时刻排最前(事实缺席按时间序如实落位,不伪造)。
	if entries[0].Name != "nomtime" || entries[1].Name != "snap-a" || entries[2].Name != "snap-b" {
		t.Fatalf("order = %+v", entries)
	}
}

// TestSnapshotGrammar 名词形与相对路径语法门(逃逸/旗形/控制字符)。
func TestSnapshotGrammar(t *testing.T) {
	for _, bad := range []string{"", ".", "..", "a/b", "a\\b", "-flag", "sp ace\t", strings.Repeat("x", 129)} {
		if err := validSnapshotName(bad); err == nil {
			t.Fatalf("validSnapshotName accepted %q", bad)
		}
	}
	if err := validSnapshotName("snap-20261008T014000-abc123"); err != nil {
		t.Fatalf("valid name rejected: %v", err)
	}
	for _, bad := range []string{"/abs", "a/../b", "a/./b", "a//b", "a\x00b", "/" + strings.Repeat("x", 4097)} {
		if err := validSnapshotRel(bad); err == nil {
			t.Fatalf("validSnapshotRel accepted %q", bad)
		}
	}
	if err := validSnapshotRel(""); err != nil {
		t.Fatalf("root rel must pass: %v", err)
	}
	if err := validSnapshotRel("docs/a.txt"); err != nil {
		t.Fatalf("normal rel must pass: %v", err)
	}
}

// TestSnapshotEntriesAndOpenFile 读面:目录子项清单/文件单节点/缺席
// NOT_FOUND/特殊节点 UNSUPPORTED/打开文件字节对锚。
func TestSnapshotEntriesAndOpenFile(t *testing.T) {
	ctx := context.Background()
	eng, uid, root := newSnapshotEngine(t)
	name := "snap-x"
	snapDir := filepath.Join(root, SnapshotNamespace, name)
	if err := os.MkdirAll(filepath.Join(snapDir, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(snapDir, "docs", "a.txt"), []byte("hello-v1"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(snapDir, "b.bin"), []byte("0123456789"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(snapDir, "b.bin"), filepath.Join(snapDir, "link.bin")); err != nil {
		t.Fatal(err)
	}

	// 根 = 子项清单(docs/sorted、b.bin、link.bin 特殊节点拒绝)。
	if _, err := eng.SnapshotEntries(ctx, uid, name, ""); err == nil {
		t.Fatal("root walk must refuse the symlink (names-and-contents only)")
	}
	// 目录子项。
	nodes, err := eng.SnapshotEntries(ctx, uid, name, "docs")
	if err != nil || len(nodes) != 1 || nodes[0].Type != "file" ||
		nodes[0].RelativePath != "docs/a.txt" || nodes[0].Size != 8 {
		t.Fatalf("dir entries = %+v, %v", nodes, err)
	}
	// 文件 = 单节点。
	nodes, err = eng.SnapshotEntries(ctx, uid, name, "b.bin")
	if err != nil || len(nodes) != 1 || nodes[0].Type != "file" || nodes[0].Size != 10 {
		t.Fatalf("file entry = %+v, %v", nodes, err)
	}
	// 缺席快照/路径 = NOT_FOUND。
	var e *errs.Error
	if _, err := eng.SnapshotEntries(ctx, uid, "snap-absent", ""); !errors.As(err, &e) || e.Code != errs.CodeNotFound {
		t.Fatalf("absent snapshot err = %v", err)
	}
	if _, err := eng.SnapshotEntries(ctx, uid, name, "docs/absent.txt"); !errors.As(err, &e) || e.Code != errs.CodeNotFound {
		t.Fatalf("absent path err = %v", err)
	}
	// 逃逸词形 = SCHEMA_INVALID(第一道门,不到文件系统)。
	if _, err := eng.SnapshotEntries(ctx, uid, name, "../../etc"); !errors.As(err, &e) || e.Code != errs.CodeSchemaInvalid {
		t.Fatalf("escape err = %v", err)
	}
	// 打开文件:句柄 + 字节数与读回内容一致。
	rc, size, err := eng.OpenSnapshotFile(ctx, uid, name, "docs/a.txt")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	got, err := io.ReadAll(rc)
	_ = rc.Close()
	if err != nil || string(got) != "hello-v1" || size != 8 {
		t.Fatalf("open = %q/%d, %v", got, size, err)
	}
	// 打开目录 = SCHEMA_INVALID;缺席 = NOT_FOUND。
	if _, _, err := eng.OpenSnapshotFile(ctx, uid, name, "docs"); !errors.As(err, &e) || e.Code != errs.CodeSchemaInvalid {
		t.Fatalf("dir open err = %v", err)
	}
	if _, _, err := eng.OpenSnapshotFile(ctx, uid, name, "absent.bin"); !errors.As(err, &e) || e.Code != errs.CodeNotFound {
		t.Fatalf("absent open err = %v", err)
	}
	// 列表读回:列表由 backend 原生重列驱动(命名空间下的真实条目)——
	// 引擎不镜像本地清单。
	entries, err := eng.ListSnapshots(ctx, uid)
	if err != nil || len(entries) != 1 || entries[0].Name != name {
		t.Fatalf("engine list must reflect the backend re-list, got %+v, %v", entries, err)
	}
}
