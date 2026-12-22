package storage

// 空间拓扑投影验收测试(naslo-d3z.6;architecture.md §3.1「展示父子关系
// 和重叠警告,不能按容量简单累加重复承载的空间」)。纯函数钉测:同输入
// 恒同输出,每场景一条验收——
//   - 嵌套同 fs:双向关系词逐字 + 去重容量只计一次(核心钉:嵌套成员
//     的容量不得在外层重复累加);
//   - 一盘多 fs(分区形态):SHARED_DISK 关系、容量各自独立可加;
//   - 跨 fs 挂载嵌套:父子关系成立而容量不去重(不同文件系统各自为真);
//   - 观察缺席:UnobservedFS/UnboundSpaces 如实声明,不冒充 0;
//   - 确定性:设备输入乱序不改变代表设备挑选与组序;
//   - 判不了的不报:路径缺席/相等不产嵌套关系。

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func topoSpace(uid, name string) Space {
	return Space{UID: uid, Name: name, Management: ManagementExternal, Availability: AvailabilityUnknown}
}

func topoBinding(spaceUID, fsUUID, wwn, serial, path string) Binding {
	return Binding{UID: "sbnd-" + spaceUID, SpaceUID: spaceUID, Provider: "fslocal",
		FsUUID: fsUUID, WWN: wwn, Serial: serial, Path: path}
}

// mustTopoDir 在 base 下建出真实目录(naslo-ukf44 腿③起嵌套判定按解析后
// 真实路径;虚构字面路径 fail-closed 不解析,无法表达祖先关系——
// storage_grants_test 的 mustHostPath 同款纪律)。
func mustTopoDir(t *testing.T, base string, elems ...string) string {
	t.Helper()
	dir := filepath.Join(append([]string{base}, elems...)...)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", dir, err)
	}
	return dir
}

// TestTopologyJudgesAncestryOnRealPaths(修前红,naslo-ukf44 腿③,
// architecture.md §5.1「父子关系按规范化真实路径的祖先关系确定」):绑定
// 经未解析路径(符号链接)纳管时字面嵌套与真实嵌套分叉——授权继承按真
// 实路径求值成立,拓扑投影的字面比对却看不见嵌套(双裁判)。
//
// 本测构造:host 是真目录(内含 sub);alias → host(符号链接);子绑定
// 字面经 alias 进(alias/sub 真实解析为 host/sub)。字面看 b 不在 a 之下,
// 真实看 b 严格在 a 之下。
func TestTopologyJudgesAncestryOnRealPaths(t *testing.T) {
	base := t.TempDir()
	host := mustTopoDir(t, base, "host")
	mustTopoDir(t, base, "host", "sub")
	alias := filepath.Join(base, "alias")
	if err := os.Symlink(host, alias); err != nil {
		t.Fatalf("symlink %s -> %s: %v", alias, host, err)
	}
	childLiteral := filepath.Join(alias, "sub")

	spaces := []Space{topoSpace("spc-a", "a"), topoSpace("spc-b", "b")}
	bindings := []Binding{
		topoBinding("spc-a", "uuid-x", "", "", host),
		topoBinding("spc-b", "uuid-x", "", "", childLiteral),
	}

	topo := BuildSpaceTopology(spaces, bindings, nil)

	aRel := relationsOf(t, topo, "spc-a")
	if !aRel["CARRIES:spc-b"] {
		t.Fatalf("spc-a relations = %v, want CARRIES:spc-b (real path of %q resolves under %q)", aRel, childLiteral, host)
	}
	if !relationsOf(t, topo, "spc-b")["NESTED_UNDER:spc-a"] {
		t.Fatalf("spc-b must be NESTED_UNDER spc-a: ancestry is judged on resolved real paths (§5.1), not literal record shape")
	}
}

// relationsOf 拉出某空间的关系集(按测试可读的 "KIND:uid" 形式)。
func relationsOf(t *testing.T, topo SpaceTopology, spaceUID string) map[string]bool {
	t.Helper()
	for _, e := range topo.Spaces {
		if e.SpaceUID != spaceUID {
			continue
		}
		out := make(map[string]bool, len(e.Relations))
		for _, r := range e.Relations {
			out[fmt.Sprintf("%s:%s", r.Kind, r.OtherSpaceUID)] = true
		}
		return out
	}
	t.Fatalf("topology has no entry for space %s", spaceUID)
	return nil
}

func TestTopologyNestedSameFSCountsCapacityOnce(t *testing.T) {
	// 核心钉:两空间绑定同一后端文件系统(fs_uuid 同),子路径嵌套——
	// 容量聚合只计该文件系统一次,嵌套成员不在外层重复累加。
	base := t.TempDir()
	spaces := []Space{topoSpace("spc-a", "a"), topoSpace("spc-b", "b")}
	bindings := []Binding{
		topoBinding("spc-a", "uuid-x", "", "", mustTopoDir(t, base, "a")),
		topoBinding("spc-b", "uuid-x", "", "", mustTopoDir(t, base, "a", "data")),
	}
	devices := []ObservedDevice{{MajorMinor: "8:0", UUID: "uuid-x", SizeBytes: 1000}}

	topo := BuildSpaceTopology(spaces, bindings, devices)

	aRel := relationsOf(t, topo, "spc-a")
	if !aRel["CARRIES:spc-b"] || !aRel["SHARED_BACKEND_FS:spc-b"] {
		t.Fatalf("spc-a relations = %v, want CARRIES:spc-b + SHARED_BACKEND_FS:spc-b", aRel)
	}
	if len(aRel) != 2 {
		t.Fatalf("spc-a relations = %v, want exactly two (no invented kinds)", aRel)
	}
	bRel := relationsOf(t, topo, "spc-b")
	if !bRel["NESTED_UNDER:spc-a"] || !bRel["SHARED_BACKEND_FS:spc-a"] {
		t.Fatalf("spc-b relations = %v, want NESTED_UNDER:spc-a + SHARED_BACKEND_FS:spc-a", bRel)
	}

	agg := topo.Aggregate
	if agg.BackendFSCount != 1 {
		t.Fatalf("BackendFSCount = %d, want 1 (same fs_uuid = one backend fs)", agg.BackendFSCount)
	}
	if len(agg.Groups) != 1 {
		t.Fatalf("groups = %d, want 1", len(agg.Groups))
	}
	g := agg.Groups[0]
	if g.FsUUID != "uuid-x" || !g.Observed || g.BytesTotal != 1000 {
		t.Fatalf("group = %+v, want uuid-x observed 1000", g)
	}
	if fmt.Sprint(g.SpaceUIDs) != "[spc-a spc-b]" {
		t.Fatalf("group members = %v, want both spaces in input order", g.SpaceUIDs)
	}
	if agg.TotalBytes != 1000 {
		// 不重复计数的验收本体:1000,不是 2000。
		t.Fatalf("TotalBytes = %d, want 1000 (nested member must NOT be added again)", agg.TotalBytes)
	}
	if agg.UnobservedFS != 0 || agg.UnboundSpaces != 0 {
		t.Fatalf("unobserved = %d unbound = %d, want 0/0", agg.UnobservedFS, agg.UnboundSpaces)
	}
}

func TestTopologyOneDiskTwoFilesystemsSharesDiskNotFS(t *testing.T) {
	// 一盘多空间(分区形态):同 wwn 不同 fs_uuid——SHARED_DISK 关系,
	// 容量是两个不同文件系统,各自独立可加(不去重),路径不嵌套。
	base := t.TempDir()
	spaces := []Space{topoSpace("spc-a", "a"), topoSpace("spc-b", "b")}
	bindings := []Binding{
		topoBinding("spc-a", "uuid-x", "wwn-w", "", mustTopoDir(t, base, "p1")),
		topoBinding("spc-b", "uuid-y", "wwn-w", "", mustTopoDir(t, base, "p2")),
	}
	devices := []ObservedDevice{
		{MajorMinor: "8:0", UUID: "uuid-x", SizeBytes: 1000},
		{MajorMinor: "8:1", UUID: "uuid-y", SizeBytes: 2000},
	}

	topo := BuildSpaceTopology(spaces, bindings, devices)

	aRel := relationsOf(t, topo, "spc-a")
	if !aRel["SHARED_DISK:spc-b"] || len(aRel) != 1 {
		t.Fatalf("spc-a relations = %v, want exactly SHARED_DISK:spc-b", aRel)
	}
	bRel := relationsOf(t, topo, "spc-b")
	if !bRel["SHARED_DISK:spc-a"] || len(bRel) != 1 {
		t.Fatalf("spc-b relations = %v, want exactly SHARED_DISK:spc-a", bRel)
	}
	agg := topo.Aggregate
	if agg.BackendFSCount != 2 {
		t.Fatalf("BackendFSCount = %d, want 2 (distinct fs)", agg.BackendFSCount)
	}
	if agg.TotalBytes != 3000 {
		t.Fatalf("TotalBytes = %d, want 3000 (distinct filesystems add up)", agg.TotalBytes)
	}
	if agg.UnobservedFS != 0 {
		t.Fatalf("UnobservedFS = %d, want 0", agg.UnobservedFS)
	}
}

func TestTopologyCrossFSNestingRelatesButDoesNotDedupe(t *testing.T) {
	// 挂载套挂载(跨 fs):父子关系按真实路径事实成立,但容量是两个不同
	// 文件系统——不去重,各自入账。
	base := t.TempDir()
	spaces := []Space{topoSpace("spc-a", "a"), topoSpace("spc-b", "b")}
	bindings := []Binding{
		topoBinding("spc-a", "uuid-x", "", "", mustTopoDir(t, base, "srv")),
		topoBinding("spc-b", "uuid-y", "", "", mustTopoDir(t, base, "srv", "data")),
	}
	devices := []ObservedDevice{
		{MajorMinor: "8:0", UUID: "uuid-x", SizeBytes: 1000},
		{MajorMinor: "8:1", UUID: "uuid-y", SizeBytes: 500},
	}

	topo := BuildSpaceTopology(spaces, bindings, devices)

	if !relationsOf(t, topo, "spc-a")["CARRIES:spc-b"] {
		t.Fatal("spc-a must carry spc-b (path prefix fact)")
	}
	if !relationsOf(t, topo, "spc-b")["NESTED_UNDER:spc-a"] {
		t.Fatal("spc-b must be NESTED_UNDER spc-a")
	}
	aRel := relationsOf(t, topo, "spc-a")
	if aRel["SHARED_BACKEND_FS:spc-b"] {
		t.Fatal("distinct fs_uuid must NOT produce SHARED_BACKEND_FS")
	}
	if topo.Aggregate.TotalBytes != 1500 {
		t.Fatalf("TotalBytes = %d, want 1500 (distinct fs count separately even when nested)", topo.Aggregate.TotalBytes)
	}
}

func TestTopologyUnobservedGroupIsDeclaredNotZero(t *testing.T) {
	// 扫描台账没有携带该 fs_uuid 的设备:组容量 Observed=false,不入
	// TotalBytes,UnobservedFS 如实 +1——缺席不是 0。
	spaces := []Space{topoSpace("spc-a", "a")}
	bindings := []Binding{topoBinding("spc-a", "uuid-z", "", "", mustTopoDir(t, t.TempDir(), "z"))}

	topo := BuildSpaceTopology(spaces, bindings, nil)

	agg := topo.Aggregate
	if agg.BackendFSCount != 1 || len(agg.Groups) != 1 {
		t.Fatalf("groups = %d/%d, want 1/1", agg.BackendFSCount, len(agg.Groups))
	}
	g := agg.Groups[0]
	if g.Observed || g.BytesTotal != 0 {
		t.Fatalf("group = %+v, want unobserved (no invented capacity)", g)
	}
	if agg.TotalBytes != 0 || agg.UnobservedFS != 1 {
		t.Fatalf("TotalBytes = %d, UnobservedFS = %d, want 0/1", agg.TotalBytes, agg.UnobservedFS)
	}
}

func TestTopologyUnboundSpaceHasNoCapacityFact(t *testing.T) {
	// External 无绑定空间:无关系行、无容量事实(UnboundSpaces 如实)。
	spaces := []Space{topoSpace("spc-a", "a"), topoSpace("spc-b", "b")}
	bindings := []Binding{topoBinding("spc-a", "uuid-x", "", "", mustTopoDir(t, t.TempDir(), "a"))}
	devices := []ObservedDevice{{MajorMinor: "8:0", UUID: "uuid-x", SizeBytes: 1000}}

	topo := BuildSpaceTopology(spaces, bindings, devices)

	if topo.Aggregate.UnboundSpaces != 1 {
		t.Fatalf("UnboundSpaces = %d, want 1", topo.Aggregate.UnboundSpaces)
	}
	bEntry := topo.Spaces[1]
	if bEntry.SpaceUID != "spc-b" || len(bEntry.Relations) != 0 {
		t.Fatalf("spc-b entry = %+v, want no relations", bEntry)
	}
	if topo.Aggregate.TotalBytes != 1000 {
		t.Fatalf("TotalBytes = %d, want 1000 (only the bound space's fs)", topo.Aggregate.TotalBytes)
	}
}

func TestTopologyEqualPathsShareFSWithoutNesting(t *testing.T) {
	// 同根两空间:共享后端文件系统成立,父子判不出(相等不算嵌套)。
	base := t.TempDir()
	sameDir := mustTopoDir(t, base, "a")
	spaces := []Space{topoSpace("spc-a", "a"), topoSpace("spc-b", "b")}
	bindings := []Binding{
		topoBinding("spc-a", "uuid-x", "", "", sameDir),
		topoBinding("spc-b", "uuid-x", "", "", sameDir),
	}

	topo := BuildSpaceTopology(spaces, bindings, nil)

	aRel := relationsOf(t, topo, "spc-a")
	if !aRel["SHARED_BACKEND_FS:spc-b"] || len(aRel) != 1 {
		t.Fatalf("spc-a relations = %v, want exactly SHARED_BACKEND_FS:spc-b", aRel)
	}
}

func TestTopologyMissingPathYieldsNoNesting(t *testing.T) {
	// 路径缺席:共享 fs 成立,嵌套判不了就不报(无可证路径事实)。
	spaces := []Space{topoSpace("spc-a", "a"), topoSpace("spc-b", "b")}
	bindings := []Binding{
		topoBinding("spc-a", "uuid-x", "", "", mustTopoDir(t, t.TempDir(), "a")),
		topoBinding("spc-b", "uuid-x", "", "", ""),
	}

	topo := BuildSpaceTopology(spaces, bindings, nil)

	bRel := relationsOf(t, topo, "spc-b")
	if bRel["NESTED_UNDER:spc-a"] || len(bRel) != 1 {
		t.Fatalf("spc-b relations = %v, want only SHARED_BACKEND_FS (path absent = no nesting claim)", bRel)
	}
}

// TestTopologyUnresolvablePathYieldsNoProvenNesting(naslo-ukf44 腿③):
// 真实路径不可证(虚构字面路径,解析失败)= fail-closed 不构成可证祖先
// 关系——共享判定照常成立,嵌套不报(现有关系词表没有「不可证」词元,
// 不发明新词;警告缺席=无可证关系,执行闸独立 fail-closed 重核)。
func TestTopologyUnresolvablePathYieldsNoProvenNesting(t *testing.T) {
	spaces := []Space{topoSpace("spc-a", "a"), topoSpace("spc-b", "b")}
	bindings := []Binding{
		topoBinding("spc-a", "uuid-x", "", "", mustTopoDir(t, t.TempDir(), "host")),
		topoBinding("spc-b", "uuid-x", "", "", "/mnt/nonexistent-host/sub"),
	}

	topo := BuildSpaceTopology(spaces, bindings, nil)

	aRel := relationsOf(t, topo, "spc-a")
	if !aRel["SHARED_BACKEND_FS:spc-b"] {
		t.Fatalf("spc-a relations = %v, want SHARED_BACKEND_FS:spc-b (identity facts are path-independent)", aRel)
	}
	if aRel["CARRIES:spc-b"] {
		t.Fatalf("spc-a relations = %v, want no CARRIES claim for an unresolvable descendant path (no provable ancestry)", aRel)
	}
}

func TestTopologySerialIdentitySharesDisk(t *testing.T) {
	// serial 重合(fs 不同)同 wwn 形态:SHARED_DISK。
	base := t.TempDir()
	spaces := []Space{topoSpace("spc-a", "a"), topoSpace("spc-b", "b")}
	bindings := []Binding{
		topoBinding("spc-a", "uuid-x", "", "ser-s", mustTopoDir(t, base, "a")),
		topoBinding("spc-b", "uuid-y", "", "ser-s", mustTopoDir(t, base, "b")),
	}

	topo := BuildSpaceTopology(spaces, bindings, nil)

	if !relationsOf(t, topo, "spc-a")["SHARED_DISK:spc-b"] {
		t.Fatal("shared serial with distinct fs must yield SHARED_DISK")
	}
}

func TestTopologyThreeSpacesOneFSDeterministic(t *testing.T) {
	// 三空间同一后端文件系统:一组三成员,容量计一次;代表设备取
	// MajorMinor 字典序第一,设备输入乱序不改变结果(确定性钉)。
	base := t.TempDir()
	spaces := []Space{topoSpace("spc-a", "a"), topoSpace("spc-b", "b"), topoSpace("spc-c", "c")}
	bindings := []Binding{
		topoBinding("spc-a", "uuid-x", "", "", mustTopoDir(t, base, "a")),
		topoBinding("spc-b", "uuid-x", "", "", mustTopoDir(t, base, "a", "b")),
		topoBinding("spc-c", "uuid-x", "", "", mustTopoDir(t, base, "a", "c")),
	}
	shuffled := []ObservedDevice{
		{MajorMinor: "8:2", UUID: "uuid-x", SizeBytes: 300},
		{MajorMinor: "8:0", UUID: "uuid-x", SizeBytes: 100},
	}

	topo := BuildSpaceTopology(spaces, bindings, shuffled)

	agg := topo.Aggregate
	if agg.BackendFSCount != 1 || len(agg.Groups) != 1 {
		t.Fatalf("groups = %d/%d, want 1/1", agg.BackendFSCount, len(agg.Groups))
	}
	g := agg.Groups[0]
	if fmt.Sprint(g.SpaceUIDs) != "[spc-a spc-b spc-c]" {
		t.Fatalf("members = %v, want input order", g.SpaceUIDs)
	}
	if !g.Observed || g.BytesTotal != 100 {
		t.Fatalf("group = %+v, want representative 8:0 (lexicographic first) size 100", g)
	}
	if agg.TotalBytes != 100 {
		t.Fatalf("TotalBytes = %d, want 100 (one fs, once)", agg.TotalBytes)
	}
	aRel := relationsOf(t, topo, "spc-a")
	// spc-a 的绑定路径是 b/c 的严格前缀:两个 CARRIES + 两个 SHARED_BACKEND_FS。
	if len(aRel) != 4 || !aRel["CARRIES:spc-b"] || !aRel["CARRIES:spc-c"] ||
		!aRel["SHARED_BACKEND_FS:spc-b"] || !aRel["SHARED_BACKEND_FS:spc-c"] {
		t.Fatalf("spc-a relations = %v, want carries+shared for both peers", aRel)
	}
}

func TestTopologyEmptyInputIsHonestZero(t *testing.T) {
	topo := BuildSpaceTopology(nil, nil, nil)
	if len(topo.Spaces) != 0 {
		t.Fatalf("spaces = %d, want 0", len(topo.Spaces))
	}
	agg := topo.Aggregate
	if agg.BackendFSCount != 0 || agg.TotalBytes != 0 || agg.UnobservedFS != 0 || agg.UnboundSpaces != 0 || len(agg.Groups) != 0 {
		t.Fatalf("aggregate = %+v, want all-zero empty", agg)
	}
}

func TestTopologyIgnoresBindingWithoutSpaceRow(t *testing.T) {
	// 悬空绑定行(空间行已不在):不参与关系与聚合,不恐慌。
	base := t.TempDir()
	spaces := []Space{topoSpace("spc-a", "a")}
	bindings := []Binding{
		topoBinding("spc-a", "uuid-x", "", "", mustTopoDir(t, base, "a")),
		topoBinding("spc-ghost", "uuid-x", "", "", mustTopoDir(t, base, "ghost")),
	}
	devices := []ObservedDevice{{MajorMinor: "8:0", UUID: "uuid-x", SizeBytes: 1000}}

	topo := BuildSpaceTopology(spaces, bindings, devices)

	if len(topo.Spaces) != 1 {
		t.Fatalf("spaces = %d, want 1", len(topo.Spaces))
	}
	if fmt.Sprint(topo.Aggregate.Groups[0].SpaceUIDs) != "[spc-a]" {
		t.Fatalf("members = %v, want only the live space", topo.Aggregate.Groups[0].SpaceUIDs)
	}
	if topo.Aggregate.TotalBytes != 1000 {
		t.Fatalf("TotalBytes = %d, want 1000", topo.Aggregate.TotalBytes)
	}
}
