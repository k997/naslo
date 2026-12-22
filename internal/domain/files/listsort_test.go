//go:build linux

package files

// listsort_test.go — 列表排序钉测(naslo-nub6p,裁决源 naslo-gdevv):
// 服务端 sort∈{name,size,mtime} / order∈{asc,desc} 的序、续页词形与成本
// 形状。
//
//   - 缺省 (name, asc) 与 ListDir 逐字节同页(现有调用面不改动即绿);
//   - name desc = 字节序整体反转,续页规则同一(计数轴换方向);
//   - size/mtime = (键值, 名字) 复合序,平局名字定序,desc 整体反转;
//     平局跨页续页不断不重;
//   - 非缺省键每页全目录 stat(O(n)/页,如实成本),窗口外条目竞态消失
//     也是 typed 失败(与名字序的窗口形状对照钉死);
//   - 锚词形拒绝:未知键/未知序/name 键带键值/键值缺名字锚。

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"naslo/internal/errs"
)

// pageNames 提取一页的名字列。
func pageNames(page ListPage) []string {
	out := make([]string, 0, len(page.Entries))
	for _, e := range page.Entries {
		out = append(out, e.Name)
	}
	return out
}

// namesEqual 比较两个名字列(顺序敏感)。
func namesEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// collectPages 以 after/afterValue 续页把目录装完,断言无重复、无空页
// (complete 前每页非空)。
func collectPages(t *testing.T, root *Root, limit int, sort ListSortKey, order ListSortOrder) []DirEntry {
	t.Helper()
	var all []DirEntry
	after := ""
	var afterValue int64
	for page := 0; ; page++ {
		p, _, err := root.ListDirOrdered("", after, afterValue, limit, sort, order)
		if err != nil {
			t.Fatalf("page %d: %v", page, err)
		}
		if !p.Complete && len(p.Entries) == 0 {
			t.Fatalf("page %d: empty page that still claims more (NextAfter=%q)", page, p.NextAfter)
		}
		all = append(all, p.Entries...)
		if p.Complete {
			return all
		}
		if p.NextAfter == "" {
			t.Fatalf("page %d: incomplete page without an anchor", page)
		}
		if sort == ListSortName && p.NextValue != 0 {
			t.Fatalf("page %d: name page must not carry a key value, got %d", page, p.NextValue)
		}
		after = p.NextAfter
		afterValue = p.NextValue
		if page > 10000 {
			t.Fatal("pagination did not terminate")
		}
	}
}

// TestListOrderedDefaultMatchesListDir — 缺省 (name, asc) 逐字节兼容:
// ListDirOrdered 与 ListDir 在同一目录上分页装出的名字列、条目字段、
// NextAfter、Complete 全同(naslo-nub6p 不变量:无新参 = 现行为)。
func TestListOrderedDefaultMatchesListDir(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []string{"b.txt", "a.txt", "c.md", "d", "e f.txt"} {
		writeTestFile(t, dir, n, "content-of-"+n)
	}
	if err := os.Mkdir(filepath.Join(dir, "zdir"), 0o755); err != nil {
		t.Fatal(err)
	}
	root := openTestRoot(t, dir)

	afterLegacy := ""
	afterOrdered := ""
	afterValue := int64(0)
	for page := 0; page < 10; page++ {
		legacy, _, err := root.ListDir("", afterLegacy, 2)
		if err != nil {
			t.Fatal(err)
		}
		ordered, _, err := root.ListDirOrdered("", afterOrdered, afterValue, 2, ListSortName, ListSortAsc)
		if err != nil {
			t.Fatal(err)
		}
		if !namesEqual(pageNames(legacy), pageNames(ordered)) {
			t.Fatalf("page %d names differ: legacy=%v ordered=%v", page, pageNames(legacy), pageNames(ordered))
		}
		for i := range legacy.Entries {
			if legacy.Entries[i] != ordered.Entries[i] {
				t.Fatalf("page %d entry %d differs: %+v vs %+v", page, i, legacy.Entries[i], ordered.Entries[i])
			}
		}
		if legacy.NextAfter != ordered.NextAfter || legacy.Complete != ordered.Complete || legacy.NextValue != ordered.NextValue {
			t.Fatalf("page %d anchor differs: legacy=(%q,%v) ordered=(%q,%v,%v)",
				page, legacy.NextAfter, legacy.Complete, ordered.NextAfter, ordered.NextValue, ordered.Complete)
		}
		if legacy.Complete {
			return
		}
		afterLegacy = legacy.NextAfter
		afterOrdered = ordered.NextAfter
		afterValue = ordered.NextValue
	}
	t.Fatal("pagination did not terminate")
}

// TestListOrderedNameKeepsWindowCost — 名字键经广义列面仍只 stat 页窗口
// (NX-0388① 成本形状不变:名字轴不需要 entry stat)。
func TestListOrderedNameKeepsWindowCost(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []string{"a", "b", "c", "d", "e", "f", "g", "h", "i"} {
		writeTestFile(t, dir, n+".txt", n)
	}
	root := openTestRoot(t, dir)

	real := fstatatFn
	var stats int
	fstatatFn = func(fd int, name string) (unix.Stat_t, error) {
		stats++
		return real(fd, name)
	}
	t.Cleanup(func() { fstatatFn = real })

	after := ""
	for page := 1; page <= 3; page++ {
		stats = 0
		res, _, err := root.ListDirOrdered("", after, 0, 3, ListSortName, ListSortAsc)
		if err != nil {
			t.Fatal(err)
		}
		if stats != 3 {
			t.Fatalf("page %d paid %d fstatat calls, want exactly 3 (window-only)", page, stats)
		}
		after = res.NextAfter
	}
}

// TestListNameDesc — 名字逆序:整列严格递减,续页跨页不断不重,锚是
// 页窗口边界名;首页(after="")从最大名开始。
func TestListNameDesc(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []string{"b", "a", "d", "c", "e"} {
		writeTestFile(t, dir, n+".txt", n)
	}
	root := openTestRoot(t, dir)

	all := collectPages(t, root, 2, ListSortName, ListSortDesc)
	want := []string{"e.txt", "d.txt", "c.txt", "b.txt", "a.txt"}
	if !namesEqual(pageNames(ListPage{Entries: all}), want) {
		t.Fatalf("desc order = %v, want %v", pageNames(ListPage{Entries: all}), want)
	}

	// 首页显式断言(锚 = 窗口边界名)。
	p1, _, err := root.ListDirOrdered("", "", 0, 2, ListSortName, ListSortDesc)
	if err != nil {
		t.Fatal(err)
	}
	if !namesEqual(pageNames(p1), []string{"e.txt", "d.txt"}) || p1.NextAfter != "d.txt" || p1.NextValue != 0 {
		t.Fatalf("page 1 = %v anchor=(%q,%d)", pageNames(p1), p1.NextAfter, p1.NextValue)
	}
	p2, _, err := root.ListDirOrdered("", p1.NextAfter, 0, 2, ListSortName, ListSortDesc)
	if err != nil {
		t.Fatal(err)
	}
	if !namesEqual(pageNames(p2), []string{"c.txt", "b.txt"}) {
		t.Fatalf("page 2 = %v", pageNames(p2))
	}
}

// TestListSizeTiebreakAndPagination — size 键:(键值, 名字) 复合序,平局
// 名字定序;平局段跨页续页不断不重(裁决钉测)。
func TestListSizeTiebreakAndPagination(t *testing.T) {
	dir := t.TempDir()
	// sizes: a=1, b=3, c=2, d=3, e=1 → asc = a,e,c,b,d(两个平局段)
	writeTestFile(t, dir, "a.txt", "x")
	writeTestFile(t, dir, "b.txt", "xxx")
	writeTestFile(t, dir, "c.txt", "xx")
	writeTestFile(t, dir, "d.txt", "xxx")
	writeTestFile(t, dir, "e.txt", "x")
	root := openTestRoot(t, dir)

	all := collectPages(t, root, 2, ListSortSize, ListSortAsc)
	want := []string{"a.txt", "e.txt", "c.txt", "b.txt", "d.txt"}
	if !namesEqual(pageNames(ListPage{Entries: all}), want) {
		t.Fatalf("size asc = %v, want %v", pageNames(ListPage{Entries: all}), want)
	}
	// 键值随行:每条目观察到的 size 与其内容长度一致。
	for _, e := range all {
		switch e.Name {
		case "a.txt", "e.txt":
			if e.Size != 1 {
				t.Fatalf("entry %q size = %d, want 1", e.Name, e.Size)
			}
		case "c.txt":
			if e.Size != 2 {
				t.Fatalf("entry %q size = %d, want 2", e.Name, e.Size)
			}
		case "b.txt", "d.txt":
			if e.Size != 3 {
				t.Fatalf("entry %q size = %d, want 3", e.Name, e.Size)
			}
		}
	}
}

// TestListSizeDescReversesComposite — desc 反转整条复合序:键值降序,平局
// 段名字也降序(裁决:desc = (键值, 名字) 复合序整体反转)。
func TestListSizeDescReversesComposite(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, dir, "a.txt", "x")
	writeTestFile(t, dir, "b.txt", "xxx")
	writeTestFile(t, dir, "c.txt", "xx")
	writeTestFile(t, dir, "d.txt", "xxx")
	writeTestFile(t, dir, "e.txt", "x")
	root := openTestRoot(t, dir)

	all := collectPages(t, root, 2, ListSortSize, ListSortDesc)
	want := []string{"d.txt", "b.txt", "c.txt", "e.txt", "a.txt"}
	if !namesEqual(pageNames(ListPage{Entries: all}), want) {
		t.Fatalf("size desc = %v, want %v", pageNames(ListPage{Entries: all}), want)
	}
}

// TestListSizeZeroAnchor — size-0 锚(空文件)续页:键值 0 是合法锚值,
// 客户端显式回传 0 后续页不断不重(omitempty 形状的裁决钉测)。
func TestListSizeZeroAnchor(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, dir, "a.txt", "")
	writeTestFile(t, dir, "b.txt", "")
	writeTestFile(t, dir, "c.txt", "x") // 1 byte:0 值平局段之后
	root := openTestRoot(t, dir)

	p1, _, err := root.ListDirOrdered("", "", 0, 2, ListSortSize, ListSortAsc)
	if err != nil {
		t.Fatal(err)
	}
	if !namesEqual(pageNames(p1), []string{"a.txt", "b.txt"}) || p1.NextValue != 0 || p1.NextAfter != "b.txt" {
		t.Fatalf("page 1 = %v anchor=(%q,%d)", pageNames(p1), p1.NextAfter, p1.NextValue)
	}
	p2, _, err := root.ListDirOrdered("", p1.NextAfter, p1.NextValue, 2, ListSortSize, ListSortAsc)
	if err != nil {
		t.Fatal(err)
	}
	if !namesEqual(pageNames(p2), []string{"c.txt"}) || !p2.Complete {
		t.Fatalf("page 2 = %v complete=%v", pageNames(p2), p2.Complete)
	}
}

// TestListMtimeOrder — mtime 键:Chtimes 钉死确定性时间源(纳秒域),
// asc/desc 各自全序,平局由名字定序。
func TestListMtimeOrder(t *testing.T) {
	dir := t.TempDir()
	base := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	// 名字序 ≠ 时间序:a 最新、d 最旧;b/c 同刻(平局 → 名字序)。
	stamps := map[string]time.Time{
		"a.txt": base.Add(3 * time.Second),
		"b.txt": base.Add(1 * time.Second),
		"c.txt": base.Add(1 * time.Second),
		"d.txt": base,
	}
	for name, mt := range stamps {
		writeTestFile(t, dir, name, "m")
		p := filepath.Join(dir, name)
		if err := os.Chtimes(p, mt, mt); err != nil {
			t.Fatal(err)
		}
	}
	root := openTestRoot(t, dir)

	allAsc := collectPages(t, root, 3, ListSortMtime, ListSortAsc)
	wantAsc := []string{"d.txt", "b.txt", "c.txt", "a.txt"}
	if !namesEqual(pageNames(ListPage{Entries: allAsc}), wantAsc) {
		t.Fatalf("mtime asc = %v, want %v", pageNames(ListPage{Entries: allAsc}), wantAsc)
	}
	// 条目的 ModTime 与键值同源(纳秒)。
	for _, e := range allAsc {
		if got := e.ModTime.UnixNano(); got != stamps[e.Name].UnixNano() {
			t.Fatalf("entry %q mtime = %d, want %d", e.Name, got, stamps[e.Name].UnixNano())
		}
	}

	allDesc := collectPages(t, root, 3, ListSortMtime, ListSortDesc)
	// 平局段 b/c 同刻:desc 反转整条复合序,平局名字也逆序 → c 先于 b。
	wantDesc := []string{"a.txt", "c.txt", "b.txt", "d.txt"}
	if !namesEqual(pageNames(ListPage{Entries: allDesc}), wantDesc) {
		t.Fatalf("mtime desc = %v, want %v (平局段 b/c 名字逆序)", pageNames(ListPage{Entries: allDesc}), wantDesc)
	}
}

// TestListByKeyStatsWholeDirectory — 非缺省键的诚实成本:每页全目录 stat
// (O(n) fstatat/页),与名字键的窗口形状对照;窗口外条目竞态消失也是
// typed 失败(键序必须观察全部候选才能建立)。
func TestListByKeyStatsWholeDirectory(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []string{"a", "b", "c", "d", "e", "f", "g", "h", "i"} {
		writeTestFile(t, dir, n+".txt", n)
	}
	root := openTestRoot(t, dir)

	real := fstatatFn
	var stats int
	fstatatFn = func(fd int, name string) (unix.Stat_t, error) {
		stats++
		return real(fd, name)
	}
	t.Cleanup(func() { fstatatFn = real })

	after := ""
	var afterValue int64
	for page := 1; page <= 3; page++ {
		stats = 0
		res, _, err := root.ListDirOrdered("", after, afterValue, 3, ListSortSize, ListSortAsc)
		if err != nil {
			t.Fatal(err)
		}
		if stats != 9 {
			t.Fatalf("page %d paid %d fstatat calls, want 9 (full-directory stat per key page)", page, stats)
		}
		after = res.NextAfter
		afterValue = res.NextValue
	}
}

// TestListByKeyOutOfWindowRaceIsTypedFailure — 键形状下窗口外条目也被
// 观察:它在续页前消失即 typed 失败(与名字序 TestListWindowRaceIsTyped
// Failure 的「窗口外删除不失败页」同一竞态、相反形状,双双钉死)。
func TestListByKeyOutOfWindowRaceIsTypedFailure(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []string{"a", "b", "c", "d", "e"} {
		writeTestFile(t, dir, n+".txt", n)
	}
	root := openTestRoot(t, dir)
	p1, _, err := root.ListDirOrdered("", "", 0, 2, ListSortSize, ListSortAsc)
	if err != nil {
		t.Fatal(err)
	}
	if !namesEqual(pageNames(p1), []string{"a.txt", "b.txt"}) {
		t.Fatalf("page 1 = %v", pageNames(p1))
	}
	// e.txt 在第 2 页窗口 [c,d] 之外——名字序绝不观察它;键形状必须观察
	// 全目录才能建立序,故它在 getdents→fstatat 之间消失即 typed 失败
	// (缝注入与 TestListWindowRaceIsTypedFailure 同一竞态形状)。
	real := fstatatFn
	var fired bool
	fstatatFn = func(fd int, name string) (unix.Stat_t, error) {
		if name == "e.txt" && !fired {
			fired = true
			if err := os.Remove(filepath.Join(dir, "e.txt")); err != nil {
				t.Fatal(err)
			}
		}
		return real(fd, name)
	}
	t.Cleanup(func() { fstatatFn = real })
	if _, _, err := root.ListDirOrdered("", p1.NextAfter, p1.NextValue, 2, ListSortSize, ListSortAsc); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("out-of-window getdents→stat race must fail a size page typed, got %v", err)
	}
}

// TestListOrderedRefusals — 锚词形纵深防御:未知键、未知序、name 键带
// 键值、键值缺名字锚、非正 limit,逐条 CodeSchemaInvalid。
func TestListOrderedRefusals(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, dir, "a.txt", "x")
	root := openTestRoot(t, dir)

	cases := []struct {
		after      string
		afterValue int64
		limit      int
		sort       ListSortKey
		order      ListSortOrder
	}{
		{"", 0, 1, "bytes", ""},           // 未知键
		{"", 0, 1, ListSortSize, "up"},    // 未知序
		{"a.txt", 7, 1, ListSortName, ""}, // name 键带键值
		{"", 7, 1, ListSortSize, ""},      // 键值缺名字锚
		{"", 0, 0, ListSortName, ""},      // 非正 limit
	}
	for i, c := range cases {
		_, _, err := root.ListDirOrdered("", c.after, c.afterValue, c.limit, c.sort, c.order)
		if !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Fatalf("case %d (%v/%v/%d) must refuse schema-shaped, got %v", i, c.sort, c.order, c.afterValue, err)
		}
	}
}

// TestListOrderedTieAcrossPagesNoDupNoGap — 平局段横跨多页(每页 1 条,
// 四个同 size 条目):锚 (size, name) 续页恰好走过全部条目,不断不重。
func TestListOrderedTieAcrossPagesNoDupNoGap(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []string{"w", "x", "y", "z"} {
		writeTestFile(t, dir, n+".txt", "same")
	}
	root := openTestRoot(t, dir)

	all := collectPages(t, root, 1, ListSortSize, ListSortAsc)
	if !namesEqual(pageNames(ListPage{Entries: all}), []string{"w.txt", "x.txt", "y.txt", "z.txt"}) {
		t.Fatalf("tied pages asc = %v", pageNames(ListPage{Entries: all}))
	}
	allDesc := collectPages(t, root, 1, ListSortSize, ListSortDesc)
	if !namesEqual(pageNames(ListPage{Entries: allDesc}), []string{"z.txt", "y.txt", "x.txt", "w.txt"}) {
		t.Fatalf("tied pages desc = %v", pageNames(ListPage{Entries: allDesc}))
	}
}

// TestListByKeySkipsForeignDevConsistently — 键形状下跨 dev 条目与名字序
// 同一(不可见、跳过):注入 dev 异常的 fstatat(挂载切换形状)后,size
// 序照常装完其余条目,锚仍是窗口边界。
func TestListByKeySkipsForeignDevConsistently(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, dir, "a.txt", "x")
	writeTestFile(t, dir, "b.txt", "xx")
	writeTestFile(t, dir, "c.txt", "xxx")
	root := openTestRoot(t, dir)

	real := fstatatFn
	fstatatFn = func(fd int, name string) (unix.Stat_t, error) {
		st, err := real(fd, name)
		if err == nil && name == "b.txt" {
			// naslo-5vxg 形状:该条目已不属导入树(dev ≠ root 锚)。
			st.Dev = st.Dev + 1
		}
		return st, err
	}
	t.Cleanup(func() { fstatatFn = real })

	all := collectPages(t, root, 2, ListSortSize, ListSortAsc)
	if !namesEqual(pageNames(ListPage{Entries: all}), []string{"a.txt", "c.txt"}) {
		t.Fatalf("foreign-dev entry must stay invisible on the key axis, got %v", pageNames(ListPage{Entries: all}))
	}
}
