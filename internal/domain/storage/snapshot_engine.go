package storage

// snapshot_engine.go — Btrfs Storage Space 的快照引擎(naslo-d3z.9,
// architecture.md §5.1「快照…按真实能力提供」;§8.1 Snapshot 是 Space
// 可选能力)。
//
// 分层(与 protection/snapshot.go 端口文件头同源裁决,本域看不见
// protection,archtest 规则 (a)):快照的真相在后端原生历史——本引擎
// 不镜像台账,列表/读取/恢复的每一次都从引擎观察面读回;产品语义
// (能力探测、禁用态、覆盖确认门、安全快照)全部在消费域,本引擎
// 永不拥有覆盖语义。本文件交付的是引擎与命令缝;与消费域端口的
// 类型适配住在装配层(cmd/nasd)。
//
// 命令缝(SpaceSnapshotBackend)由 Provider 实现(internal/providers/
// btrfs.SnapshotBackend,装配注入;本域永不 import Provider 包)。
// 域与缝的分工:后端返回原生事实(全部快照子卷、show 探测量子),
// 命名空间语义(哪些子卷算本产品的快照)归本域。
//
// Btrfs 快照的真实约束(纪律 9,实机词形钉死于 providers/btrfs/
// testdata/btrfs-snapshot-*.txt;Probe 按此逐级裁决,词逐字上屏):
//   - subvolume snapshot 只作用于 subvolume——空间绑定路径必须是
//     btrfs subvolume 根(产品空间=挂载根=顶层 subvol id 5;普通目录
//     不可快照,BTRFS_NOT_SUBVOLUME);
//   - 路径必须在 btrfs 上(未挂载/其他 fs 不可,SPACE_NOT_BTRFS);
//   - 创建快照要向空间写入(目标在空间内)——只读挂载/只读子卷
//     不可快照(SPACE_MOUNT_READ_ONLY);
//   - 快照命名空间 = 空间根下 snapshot/ 普通目录(segment 已被 files/
//     versions 数据面保留,datapath.go reservedReadSegments;新快照
//     是其下只读子卷,snapshot -r 词形在 argv 层钉死可写快照不可
//     表达);嵌套快照在彼此视图内是空目录 stub(list -s 不列出,
//     历史读取走活路径,不穿其他快照——实机语义 testdata 在案)。

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
	"naslo/internal/errs"
	"naslo/internal/executil"
	"naslo/internal/ids"
)

// SnapshotNamespace 是空间根下快照命名空间目录(segment 词与 files/
// versions 数据面保留段同源单点;本常量是本域的本地声明,数据面保留
// 表归各消费面)。快照是其下的一级只读子卷。
const SnapshotNamespace = "snapshot"

// 快照探测/禁用态 reason 词(Details/Support.Reason 逐字上屏;空串
// reason 由消费域回填其后端缺省词)。每个词 = 一级真实约束。
const (
	// ReasonSnapshotSpaceUnbound:空间无后端绑定行(或绑定无路径)。
	ReasonSnapshotSpaceUnbound = "SPACE_BINDING_ABSENT"
	// ReasonSnapshotSpacePathAbsent:绑定路径在宿主上不存在。
	ReasonSnapshotSpacePathAbsent = "SPACE_PATH_ABSENT"
	// ReasonSnapshotSpaceReadOnly:空间根只读(挂载或子卷旗标)——创建
	// 快照要向空间写目标,只读空间不可快照。
	ReasonSnapshotSpaceReadOnly = "SPACE_MOUNT_READ_ONLY"
	// ReasonSnapshotNotBtrfs:路径不在 btrfs 上(未挂载/其他 fs)。
	ReasonSnapshotNotBtrfs = "SPACE_NOT_BTRFS"
	// ReasonSnapshotNotSubvolume:在 btrfs 上但不是 subvolume(普通目录
	// ——subvolume snapshot 只作用于 subvolume)。
	ReasonSnapshotNotSubvolume = "BTRFS_NOT_SUBVOLUME"
	// ReasonSnapshotToolsAbsent:btrfs 工具缺席(EXEC_CLASS_UNREGISTERED
	// ——诚实缺席,不是探测失败)。
	ReasonSnapshotToolsAbsent = "BTRFS_TOOLS_ABSENT"
)

// SnapshotSupport 是一次探测的裁决(与消费域端口同形;Supported=false
// 时 Reason 必须带词)。
type SnapshotSupport struct {
	Supported bool
	Reason    string
}

// SnapshotSubvolumeInfo 是 show 探测的量子:Exists=false 是观察完成的
// 裁决(不是探测失败),Reason 携带裁决词(SPACE_NOT_BTRFS /
// BTRFS_NOT_SUBVOLUME);ReadOnly 是子卷只读旗标。
type SnapshotSubvolumeInfo struct {
	Exists   bool
	ReadOnly bool
	Reason   string
}

// SnapshotSubvolume 是后端原生历史里的一条快照子卷:Name 是末段名,
// RelPath 是相对查询挂载根的树内路径(命名空间过滤依据),CreatedAt
// 是 otime(节点 UTC;后端不报告 = 零值,事实缺席不伪造时间)。
type SnapshotSubvolume struct {
	Name      string
	RelPath   string
	CreatedAt time.Time
}

// SpaceSnapshotEntry 是一个空间的快照条目(引擎读回的事实)。
type SpaceSnapshotEntry struct {
	Name      string
	CreatedAt time.Time
}

// SnapshotNode 是快照内一个路径的观察(类型词与恢复面同词表:"file"/
// "dir" 之外本引擎 typed 拒绝——NAMES_CONTENTS_ONLY 的第一道门)。
type SnapshotNode struct {
	RelativePath string
	Type         string
	Size         int64
}

// SpaceSnapshotBackend 是快照命令缝(消费方窄端口;Provider 实现,
// 装配注入)。每个方法读回优先:返回事实来自命令自身输出;结局不明
// 的执行(EXEC_UNCERTAIN)typed 原样上抛,由本引擎折叠。
type SpaceSnapshotBackend interface {
	// Show 探测一个路径:Exists=false 是观察完成的裁决(Roots 携带
	// 裁决词);观察失败(工具缺席/不可达)返回错误。
	Show(ctx context.Context, path string) (SnapshotSubvolumeInfo, error)
	// ListSnapshotSubvolumes 读回一个挂载根下全部快照子卷(后端原生
	// 全集,命名空间过滤归本域;空集 = 空 slice)。
	ListSnapshotSubvolumes(ctx context.Context, root string) ([]SnapshotSubvolume, error)
	// CreateSnapshotSubvolume 创建只读快照(-r 词形由 Provider 钉死)。
	// 非零退出 = typed 确定性拒绝;被杀 = EXEC_UNCERTAIN 原样上抛。
	CreateSnapshotSubvolume(ctx context.Context, src, dst string) error
}

// SpaceSnapshotEngine 是 btrfs 空间的快照引擎。构造期注入命令缝;
// db 是控制库(空间→绑定解析)。
type SpaceSnapshotEngine struct {
	db      ControlDB
	backend SpaceSnapshotBackend
	now     func() time.Time
}

// NewSpaceSnapshotEngine 构造引擎(backend 必填,构造期 fail-closed)。
func NewSpaceSnapshotEngine(db ControlDB, backend SpaceSnapshotBackend) (*SpaceSnapshotEngine, error) {
	if backend == nil {
		return nil, errs.E(errs.CodeSchemaInvalid, "storage: snapshot engine requires a backend")
	}
	return &SpaceSnapshotEngine{db: db, backend: backend, now: time.Now}, nil
}

// snapshotSpace 解析一个空间的 btrfs 绑定事实(空间→后端寻址的唯一
// 形):空间在册且绑定 Provider=btrfs 且绑定路径非空。其余 typed 拒绝
// ——寻址证明不了就动不了。
func (e *SpaceSnapshotEngine) snapshotSpace(ctx context.Context, spaceUID string) (Binding, error) {
	bindings, err := ListBindings(ctx, e.db)
	if err != nil {
		return Binding{}, fmt.Errorf("storage: space bindings read: %w", err)
	}
	for _, b := range bindings {
		if b.SpaceUID == spaceUID {
			if b.Provider != BackendBtrfs {
				return Binding{}, errs.E(errs.CodeUnsupported,
					"storage: space backend does not belong to this snapshot engine",
					"spaceUid", spaceUID, "provider", b.Provider)
			}
			if strings.TrimSpace(b.Path) == "" {
				return Binding{}, errs.E(errs.CodeNotFound,
					"storage: space binding carries no mount root path",
					"spaceUid", spaceUID, "reason", ReasonSnapshotSpaceUnbound)
			}
			return b, nil
		}
	}
	return Binding{}, errs.E(errs.CodeNotFound,
		"storage: space has no backend binding", "spaceUid", spaceUID,
		"reason", ReasonSnapshotSpaceUnbound)
}

// ProbeSnapshotSupport 探测一个空间的快照能力(probe-then-act 的前腿)。
// 按真实约束逐级裁决(词表见文件头);观察失败(不可观察≠不支持)
// 原样上抛,绝不折叠成禁用态。
func (e *SpaceSnapshotEngine) ProbeSnapshotSupport(ctx context.Context, spaceUID string) (SnapshotSupport, error) {
	binding, err := e.snapshotSpace(ctx, spaceUID)
	if err != nil {
		// 非本引擎后端=能力缺席的可观察裁决(空 reason,消费域回填其
		// 后端缺省词);无绑定同族;其余寻址失败原样上抛。
		var e2 *errs.Error
		if errors.As(err, &e2) && e2.Code == errs.CodeUnsupported {
			return SnapshotSupport{Supported: false}, nil
		}
		if support, ok := foldProbeRefusal(err); ok {
			return support, nil
		}
		return SnapshotSupport{}, err
	}
	root := filepath.Clean(binding.Path)
	if _, err := os.Lstat(root); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return SnapshotSupport{Supported: false, Reason: ReasonSnapshotSpacePathAbsent}, nil
		}
		return SnapshotSupport{}, fmt.Errorf("storage: snapshot probe of %s: %w", root, err)
	}
	// 写入可用性:创建快照要向空间写目标;只读挂载上 access(W_OK) 以
	// EROFS 回答(access(2):EROFS = 只读文件系统上的写请求;根用户对
	// 只读挂载同样如此——内核语义)。
	if err := unix.Access(root, unix.W_OK); errors.Is(err, syscall.EROFS) {
		return SnapshotSupport{Supported: false, Reason: ReasonSnapshotSpaceReadOnly}, nil
	}
	info, err := e.backend.Show(ctx, root)
	if err != nil {
		if support, ok := foldBackendUnavailable(err); ok {
			return support, nil
		}
		return SnapshotSupport{}, fmt.Errorf("storage: snapshot probe of %s: %w", root, err)
	}
	if !info.Exists {
		reason := info.Reason
		if reason == "" {
			reason = ReasonSnapshotNotBtrfs
		}
		return SnapshotSupport{Supported: false, Reason: reason}, nil
	}
	if info.ReadOnly {
		return SnapshotSupport{Supported: false, Reason: ReasonSnapshotSpaceReadOnly}, nil
	}
	return SnapshotSupport{Supported: true}, nil
}

// foldProbeRefusal 把空间寻址拒绝折成探测裁决(无绑定=能力缺席的可
// 观察事实,不是探测失败);其余错误原样上抛。
func foldProbeRefusal(err error) (SnapshotSupport, bool) {
	var e *errs.Error
	if !errors.As(err, &e) || e.Code != errs.CodeNotFound {
		return SnapshotSupport{}, false
	}
	if e.Details["reason"] == ReasonSnapshotSpaceUnbound {
		return SnapshotSupport{Supported: false, Reason: ReasonSnapshotSpaceUnbound}, true
	}
	return SnapshotSupport{}, false
}

// foldBackendUnavailable 把工具缺席(EXEC_CLASS_UNREGISTERED)折成探测
// 裁决——诚实缺席;其余 exec 错误是探测失败,原样上抛。
func foldBackendUnavailable(err error) (SnapshotSupport, bool) {
	var e *errs.Error
	if errors.As(err, &e) && e.Code == executil.CodeClassUnregistered {
		return SnapshotSupport{Supported: false, Reason: ReasonSnapshotToolsAbsent}, true
	}
	return SnapshotSupport{}, false
}

// ListSnapshots 读回一个空间的快照历史(命名空间过滤后的原生事实;
// 后端原生历史是唯一真相)。快照缺席的历史 = 空 slice(合法,不是
// 失败);时间未报告 = 零值。
func (e *SpaceSnapshotEngine) ListSnapshots(ctx context.Context, spaceUID string) ([]SpaceSnapshotEntry, error) {
	binding, err := e.snapshotSpace(ctx, spaceUID)
	if err != nil {
		return nil, err
	}
	subs, err := e.backend.ListSnapshotSubvolumes(ctx, filepath.Clean(binding.Path))
	if err != nil {
		return nil, fmt.Errorf("storage: snapshot list of space %s: %w", spaceUID, err)
	}
	out := make([]SpaceSnapshotEntry, 0, len(subs))
	for _, s := range subs {
		if s.RelPath != SnapshotNamespace+"/"+s.Name {
			continue // 命名空间外的快照子卷不是本产品的快照
		}
		out = append(out, SpaceSnapshotEntry{Name: s.Name, CreatedAt: s.CreatedAt})
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.Before(out[j].CreatedAt)
		}
		return out[i].Name < out[j].Name
	})
	return out, nil
}

// SnapshotNameFor 渲染产品快照名:引擎词形 snap-<UTC 紧凑时刻>-<hex6>
// (单段、排序友好、冲突由后缀承担;词形由 validSnapshotName 钉死,
// 钉测锁死同形)。
func SnapshotNameFor(t time.Time) string {
	return "snap-" + t.UTC().Format("20060102T150405") + "-" + ids.NewHex(6)
}

// validSnapshotName 钉快照名词形:恰一段(无分隔符)、非 "."/".."、
// 无控制字符、不以 "-" 开头(旗形)、有界。命名空间内寻址的第一道门。
func validSnapshotName(name string) error {
	switch {
	case name == "":
		return errs.E(errs.CodeSchemaInvalid, "storage: snapshot name is required")
	case strings.ContainsAny(name, "/\\"):
		return errs.E(errs.CodeSchemaInvalid, "storage: snapshot name must be a single path segment", "name", name)
	case name == "." || name == "..":
		return errs.E(errs.CodeSchemaInvalid, "storage: snapshot name must not be a relative segment", "name", name)
	case strings.ContainsAny(name, "\x00\r\n\t"):
		return errs.E(errs.CodeSchemaInvalid, "storage: snapshot name must not carry control characters", "name", name)
	case strings.HasPrefix(name, "-"):
		return errs.E(errs.CodeSchemaInvalid, "storage: snapshot name must not start with '-' (flag-shaped)", "name", name)
	case len(name) > 128:
		return errs.E(errs.CodeSchemaInvalid, "storage: snapshot name exceeds the 128-byte budget", "name", name)
	}
	return nil
}

// validSnapshotRel 钉快照内相对路径语法(与恢复面清单同语法:相对、
// 无 "."/".."/空段、无 NUL、有界、段数有界)。
func validSnapshotRel(rel string) error {
	switch {
	case rel == "":
		return nil // 根
	case strings.HasPrefix(rel, "/"):
		return errs.E(errs.CodeSchemaInvalid, "storage: snapshot path must be relative to the snapshot root", "rel", rel)
	case strings.ContainsRune(rel, 0):
		return errs.E(errs.CodeSchemaInvalid, "storage: snapshot path must not contain NUL")
	case len(rel) > 4096:
		return errs.E(errs.CodeSchemaInvalid, "storage: snapshot path exceeds the 4096-byte budget")
	}
	segs := strings.Split(rel, "/")
	if len(segs) > 256 {
		return errs.E(errs.CodeSchemaInvalid, "storage: snapshot path exceeds 256 segments")
	}
	for _, seg := range segs {
		switch {
		case seg == "" || seg == "." || seg == "..":
			return errs.E(errs.CodeSchemaInvalid, "storage: snapshot path must not contain empty, '.' or '..' segments", "rel", rel)
		case len(seg) > 255:
			return errs.E(errs.CodeSchemaInvalid, "storage: snapshot path segment exceeds 255 bytes", "rel", rel)
		}
	}
	return nil
}

// CreateSnapshot 创建一个只读快照并读回其事实:entry 来自创建后的
// 引擎侧重列 + show 只读旗标复核(安静的 stdout 回执不自证创建,
// 写后必观察)。结局不可证明 = typed OPERATION_UNCERTAIN(消费域把
// 它译成其端口词汇,让客户端去重观察,永不盲重试)。
func (e *SpaceSnapshotEngine) CreateSnapshot(ctx context.Context, spaceUID string) (SpaceSnapshotEntry, error) {
	binding, err := e.snapshotSpace(ctx, spaceUID)
	if err != nil {
		return SpaceSnapshotEntry{}, err
	}
	root := filepath.Clean(binding.Path)
	nsDir := filepath.Join(root, SnapshotNamespace)
	if err := os.MkdirAll(nsDir, 0o755); err != nil {
		return SpaceSnapshotEntry{}, errs.E(errs.CodeDependencyBlocked,
			"storage: snapshot namespace directory create failed", "dir", nsDir, "cause", err.Error())
	}
	name := SnapshotNameFor(e.now())
	if err := validSnapshotName(name); err != nil {
		return SpaceSnapshotEntry{}, err
	}
	dst := filepath.Join(nsDir, name)
	if err := e.backend.CreateSnapshotSubvolume(ctx, root, dst); err != nil {
		return SpaceSnapshotEntry{}, err // 三态折叠在缝(确定性拒绝/EXEC_UNCERTAIN 原样上抛)
	}
	// 读回认账(写后必观察):重列在册 + show 只读旗标,二者缺一即
	// 结果不明。
	entries, err := e.ListSnapshots(ctx, spaceUID)
	if err != nil {
		return SpaceSnapshotEntry{}, e.unprovenCreate(name, err)
	}
	var entry *SpaceSnapshotEntry
	for i := range entries {
		if entries[i].Name == name {
			entry = &entries[i]
			break
		}
	}
	if entry == nil {
		return SpaceSnapshotEntry{}, e.unprovenCreate(name,
			errors.New("snapshot is absent from the post-create re-list"))
	}
	info, err := e.backend.Show(ctx, dst)
	if err != nil {
		return SpaceSnapshotEntry{}, e.unprovenCreate(name, err)
	}
	if !info.Exists || !info.ReadOnly {
		return SpaceSnapshotEntry{}, e.unprovenCreate(name,
			errors.New("post-create read-back does not confirm a read-only snapshot subvolume"))
	}
	return *entry, nil
}

// unprovenCreate 是「创建已发出而读回证明不了」的统一 typed 形态
// (OPERATION_UNCERTAIN:结果不明,先重观察,永不盲重试)。
func (e *SpaceSnapshotEngine) unprovenCreate(name string, cause error) error {
	return errs.E(errs.CodeOperationUncertain,
		"storage: snapshot create exited but the read-back does not confirm the outcome; re-observe before any retry",
		"snapshot", name, "cause", cause.Error())
}

// snapshotEntryPath 解析快照内条目的宿主绝对路径(活路径只读访问:
// 只读子卷经空间挂载根直接可寻,实机 EROFS 语义是只读性的内核证据)。
func snapshotEntryPath(root, name, rel string) (string, error) {
	if err := validSnapshotName(name); err != nil {
		return "", err
	}
	if err := validSnapshotRel(rel); err != nil {
		return "", err
	}
	p := filepath.Join(root, SnapshotNamespace, name)
	if rel != "" {
		p = filepath.Join(p, filepath.FromSlash(rel))
	}
	return p, nil
}

// SnapshotEntries 读回快照内一个路径的观察:rel 为空 = 根(返回其子项
// 清单);目录返回子项清单;文件返回单节点。快照缺席/路径不存在 =
// typed NOT_FOUND;file/dir 之外的节点类型 = typed UNSUPPORTED
// (NAMES_CONTENTS_ONLY 第一道门)。
func (e *SpaceSnapshotEngine) SnapshotEntries(ctx context.Context, spaceUID, snapshotName, rel string) ([]SnapshotNode, error) {
	binding, err := e.snapshotSpace(ctx, spaceUID)
	if err != nil {
		return nil, err
	}
	p, err := snapshotEntryPath(filepath.Clean(binding.Path), snapshotName, rel)
	if err != nil {
		return nil, err
	}
	fi, err := os.Lstat(p)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, errs.E(errs.CodeNotFound,
			"storage: snapshot or path is not present in the backend history",
			"spaceUid", spaceUID, "snapshot", snapshotName, "rel", rel)
	}
	if err != nil {
		return nil, fmt.Errorf("storage: snapshot read of %s: %w", p, err)
	}
	if !fi.IsDir() {
		node, err := snapshotNodeOf(rel, p, fi)
		if err != nil {
			return nil, err
		}
		return []SnapshotNode{node}, nil
	}
	dir, err := os.ReadDir(p)
	if err != nil {
		return nil, fmt.Errorf("storage: snapshot read of %s: %w", p, err)
	}
	out := make([]SnapshotNode, 0, len(dir))
	for _, d := range dir {
		childRel := d.Name()
		if rel != "" {
			childRel = rel + "/" + d.Name()
		}
		child := filepath.Join(p, d.Name())
		cfi, err := d.Info()
		if err != nil {
			return nil, fmt.Errorf("storage: snapshot read of %s: %w", child, err)
		}
		node, err := snapshotNodeOf(childRel, child, cfi)
		if err != nil {
			return nil, err
		}
		out = append(out, node)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].RelativePath < out[j].RelativePath })
	return out, nil
}

// snapshotNodeOf 把一个目录项折成 SnapshotNode:regular → "file",
// dir → "dir",其余(symlink/设备/fifo/socket)typed UNSUPPORTED
// ——历史读取与恢复只携带名字与内容,特殊节点永不激活。
func snapshotNodeOf(rel, path string, fi os.FileInfo) (SnapshotNode, error) {
	switch {
	case fi.IsDir():
		return SnapshotNode{RelativePath: rel, Type: "dir"}, nil
	case fi.Mode().IsRegular():
		return SnapshotNode{RelativePath: rel, Type: "file", Size: fi.Size()}, nil
	default:
		return SnapshotNode{}, errs.E(errs.CodeUnsupported,
			"storage: snapshot node type is outside the names-and-contents vocabulary; history reads never activate special nodes",
			"rel", rel, "mode", fi.Mode().String())
	}
}

// OpenSnapshotFile 打开快照内一个文件的历史内容(非破坏性历史读取:
// 只读句柄,永不落任何写路径)与引擎报告的字节数。句柄由调用方关闭。
// 快照/文件缺席 = typed NOT_FOUND;目录 = typed SCHEMA_INVALID。
func (e *SpaceSnapshotEngine) OpenSnapshotFile(ctx context.Context, spaceUID, snapshotName, rel string) (io.ReadCloser, int64, error) {
	binding, err := e.snapshotSpace(ctx, spaceUID)
	if err != nil {
		return nil, 0, err
	}
	p, err := snapshotEntryPath(filepath.Clean(binding.Path), snapshotName, rel)
	if err != nil {
		return nil, 0, err
	}
	fi, err := os.Lstat(p)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, 0, errs.E(errs.CodeNotFound,
			"storage: snapshot file is not present in the backend history",
			"spaceUid", spaceUID, "snapshot", snapshotName, "rel", rel)
	}
	if err != nil {
		return nil, 0, fmt.Errorf("storage: snapshot file open of %s: %w", p, err)
	}
	if !fi.Mode().IsRegular() {
		return nil, 0, errs.E(errs.CodeSchemaInvalid,
			"storage: snapshot path is not a regular file", "rel", rel)
	}
	f, err := os.Open(p)
	if err != nil {
		return nil, 0, fmt.Errorf("storage: snapshot file open of %s: %w", p, err)
	}
	return f, fi.Size(), nil
}
