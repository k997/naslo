package lvm

// budget_test.go — 类预算表的单源钉测(naslo-0o2m):ClassBudget 与
// executil 注册的同一批类规格一致——跨进程装配的通道侧按 ClassBudget
// 给投递呼叫定预算,漂移即通道预算与执行端超时失配。

import (
	"testing"

	"naslo/internal/executil"
)

func TestClassBudgetMirrorsRegisteredSpecs(t *testing.T) {
	RegisterClasses(DefaultTools())
	for _, name := range []string{
		ClassPVReport, ClassVGReport, ClassLVReport,
		ClassPVCreate, ClassVGCreate, ClassLVCreate, ClassVGChange,
	} {
		budget, ok := ClassBudget(name)
		if !ok {
			t.Fatalf("class %q carries no budget", name)
		}
		cls, ok := executil.Lookup(name)
		if !ok {
			t.Fatalf("class %q not in registry (tool absent on this host; the budget table must still answer)", name)
		}
		if budget != cls.Timeout {
			t.Fatalf("class %q budget %v != registered timeout %v", name, budget, cls.Timeout)
		}
	}
	if _, ok := ClassBudget("lvm.not.a.class"); ok {
		t.Fatal("out-of-vocabulary class carries a budget; ClassBudget must refuse")
	}
}
