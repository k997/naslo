package main

// naslo-yxcjw 组合根钉测：agg 通道的类装配只从封闭白名单取规格（逐字段
// 拷贝、工具缺席跳过、围栏缺席时 zfs 数据集两类别进），且 helper 进程内
// 不存在 executil 执行面——本包只允许 executil.Lookup（装配期读规格），
// Run/Start/RunWithStdin 一律不得出现（唯一的 spawn 面是 execRunner /
// helper.Runner 注入）。

import (
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"naslo/internal/executil"
	"naslo/internal/helper"
	"naslo/internal/providers/zfs"
)

// TestAggAssemblyPinsTheClosedWhitelist 用替身 Lookup 钉装配机械：查询集
// 恰为封闭白名单（表外类从不查询——即使它们已在 executil 注册表里），
// 围栏缺席时 zfs 数据集创建/挂载两类被剔除，工具缺席（Lookup false）静默
// 跳过，字段逐一同源拷贝。
func TestAggAssemblyPinsTheClosedWhitelist(t *testing.T) {
	var queried []string
	spec := func(name string) executil.Class {
		return executil.Class{
			Name: name, Bin: "/bin/" + name,
			Args:       executil.ExactArgs(name),
			Timeout:    42 * time.Second,
			CancelSafe: true,
		}
	}
	lookup := func(name string) (executil.Class, bool) {
		queried = append(queried, name)
		return spec(name), true
	}

	got := assembleAggClasses(lookup, &helper.AggDatasetFence{
		CreateClass: zfs.ClassDatasetCreate, MountClass: zfs.ClassDatasetMount,
		ProbeClass: zfs.ClassDatasetGet, Roots: []string{t.TempDir()},
	})
	// 1) 查询集 = 白名单全集：表外类（如 btrfs 的 device scan、zfs 的
	// scrub/export）从不被查询，因此永远进不了 helper 动作族。
	if len(queried) != len(aggClassWhitelist) {
		t.Fatalf("queried %d classes, want exactly the %d-entry whitelist: %v", len(queried), len(aggClassWhitelist), queried)
	}
	if len(got) != len(aggClassWhitelist) {
		t.Fatalf("assembled %d specs, want %d", len(got), len(aggClassWhitelist))
	}
	// 2) 逐字段同源：Bin/预算/读写性拷贝自注册表条目，argv 策略是同一
	// 函数对象（同形 argv 判定一致）。
	for _, g := range got {
		want := spec(g.Name)
		if g.Bin != want.Bin || g.Timeout != want.Timeout || g.CancelSafe != want.CancelSafe {
			t.Fatalf("spec %q = %+v, want fields copied from the registry entry %+v", g.Name, g, want)
		}
		if g.Args == nil || g.Args([]string{g.Name}) != nil {
			t.Fatalf("spec %q did not carry the registry argv policy", g.Name)
		}
	}
	// 3) 围栏缺席：zfs 数据集创建/挂载两类不进入（无围栏的挂载面不开）。
	unfenced := assembleAggClasses(func(name string) (executil.Class, bool) {
		return spec(name), true
	}, nil)
	for _, g := range unfenced {
		if g.Name == zfs.ClassDatasetCreate || g.Name == zfs.ClassDatasetMount {
			t.Fatalf("unfenced assembly carries %q; the zfs dataset mount channel must stay closed without a fence", g.Name)
		}
	}
	if len(unfenced) != len(aggClassWhitelist)-2 {
		t.Fatalf("unfenced assembly = %d specs, want whitelist minus the two dataset classes (%d)", len(unfenced), len(aggClassWhitelist)-2)
	}
	// 4) 工具缺席（Lookup false）静默跳过——对应动作不注册（诚实缺席）。
	absent := assembleAggClasses(func(name string) (executil.Class, bool) {
		if name == zfs.ClassPoolDestroy {
			return executil.Class{}, false
		}
		return spec(name), true
	}, nil)
	for _, g := range absent {
		if g.Name == zfs.ClassPoolDestroy {
			t.Fatal("assembly kept a class the registry does not carry")
		}
	}
}

// TestAggAssemblyMatchesTheLiveRegistry 在真实进程注册表上核同源：凡装配
// 产物都必须能在 executil 注册表里找到同名同 Bin 同预算的条目（providers
// init 注册的规格是唯一来源），且每个产物的动作名都在 storage.agg 前缀下。
func TestAggAssemblyMatchesTheLiveRegistry(t *testing.T) {
	specs := assembleAggClasses(executil.Lookup, nil)
	for _, s := range specs {
		live, ok := executil.Lookup(s.Name)
		if !ok {
			t.Fatalf("assembled class %q is not in the live registry", s.Name)
		}
		if s.Bin != live.Bin || s.Timeout != live.Timeout || s.CancelSafe != live.CancelSafe {
			t.Fatalf("assembled class %q drifted from the live registry: %+v vs %+v", s.Name, s, live)
		}
		if !strings.HasPrefix(helper.AggActionName(s.Name), helper.ActionAggPrefix) {
			t.Fatalf("class %q renders an action outside the agg prefix", s.Name)
		}
	}
	if len(specs) == 0 {
		t.Skip("no provider tools installed on this host; the live-registry leg is vacuous (unit leg above pins the machinery)")
	}
}

// TestHelperActionsExposeOnlyWhitelistClasses 钉动作面：用组合根同一份
// 装配产物登记 agg 族，Registry.Types() 里的每个 storage.agg.* 动作都必
// 须对应白名单类——进程内 executil 注册表即使因 provider init() 携带更多
// 类（工具在场时的事实），也无一能经 helper 动作面触达（唯一的 spawn 缝
// 是注入 Runner，helper 包不 import executil）。
//
// 关于「注册类 ⊆ 白名单」的字面陈述：executil 注册表没有枚举 API（也不
// 在本批写集内），且五个 provider 包的 init() 在导入期自注册全部命令类
// ——严格子集关系在当前装配下不可达也不是本票的要害。要害是**可达执行
// 面**：helper 动作只绑定白名单类（本测钉住），进程内任何生产文件都不
// 调用 executil 执行动词（TestHelperProcessHasNoExecutilExecutionFace），
// internal/helper 的依赖闭包无 os/exec（archtest 规则 f 传递版）。三条
// 合起来才是「root 进程只有一条 spawn 面」的可查陈述。
func TestHelperActionsExposeOnlyWhitelistClasses(t *testing.T) {
	allowed := map[string]bool{}
	for _, name := range aggClassWhitelist {
		allowed[name] = true
	}
	specs := assembleAggClasses(executil.Lookup, nil)
	r := helper.NewRegistry()
	runner := helper.RunnerFunc(func(context.Context, helper.SpawnPlan) (helper.Invocation, error) {
		return helper.Invocation{}, nil
	})
	registered, err := r.RegisterAggFamily(helper.AggTools{Runner: runner, Classes: specs})
	if err != nil {
		t.Fatalf("register agg family: %v", err)
	}
	if len(registered) != len(specs) {
		t.Fatalf("registered %d actions for %d specs", len(registered), len(specs))
	}
	for _, action := range r.Types() {
		class, ok := strings.CutPrefix(action, helper.ActionAggPrefix)
		if !ok {
			continue // other families are not this pin's subject
		}
		if !allowed[class] {
			t.Fatalf("helper exposes agg action %q whose class is outside the closed whitelist", action)
		}
	}
}

// TestHelperProcessHasNoExecutilExecutionFace 钉进程级边界：cmd/nas-helper
// 的生产文件只允许 executil.Lookup（装配期读类规格）；Run/Start/
// RunWithStdin 等执行动词一律不得出现——helper 的唯一 spawn 面是注入的
// Runner（execRunner）。internal/helper 侧的传递依赖由 archtest 规则 f 钉。
func TestHelperProcessHasNoExecutilExecutionFace(t *testing.T) {
	forbidden := map[string]bool{"Run": true, "Start": true, "RunWithStdin": true}
	dir := "."
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read cmd/nas-helper: %v", err)
	}
	fset := token.NewFileSet()
	checked := 0
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		checked++
		file, err := parser.ParseFile(fset, filepath.Join(dir, name), nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", name, err)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			sel, ok := n.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			pkg, ok := sel.X.(*ast.Ident)
			if !ok || pkg.Name != "executil" {
				return true
			}
			if forbidden[sel.Sel.Name] {
				t.Errorf("%s calls executil.%s: the helper process must carry no executil execution face (skills: injected Runner only)", name, sel.Sel.Name)
			}
			return true
		})
	}
	if checked == 0 {
		t.Fatal("no production files inspected")
	}
}
