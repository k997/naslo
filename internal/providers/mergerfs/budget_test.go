package mergerfs

// budget_test.go — 类预算表的单源钉测(naslo-0o2m):ClassBudget 与
// executil 注册的同一批类规格一致——跨进程装配的通道侧按 ClassBudget
// 给投递呼叫定预算,漂移即通道预算与执行端超时失配。

import (
	"testing"

	"naslo/internal/executil"
)

func TestClassBudgetMirrorsRegisteredSpecs(t *testing.T) {
	RegisterClasses(DefaultTools())
	for _, name := range []string{ClassMount, ClassUnmount} {
		// 预算是装配常量,不是本机工具事实:工具缺席只跳过 executil 注册,
		// 不注销预算——本机 mergerfs 缺席时 ClassBudget 也必须作答。
		budget, ok := ClassBudget(name)
		if !ok {
			t.Fatalf("class %q carries no budget", name)
		}
		if cls, ok := executil.Lookup(name); ok && budget != cls.Timeout {
			t.Fatalf("class %q budget %v != registered timeout %v", name, budget, cls.Timeout)
		}
	}
	if _, ok := ClassBudget("mergerfs.not.a.class"); ok {
		t.Fatal("out-of-vocabulary class carries a budget; ClassBudget must refuse")
	}
}
