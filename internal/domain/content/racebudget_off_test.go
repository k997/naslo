//go:build !race

// racebudget_off_test.go — 默认(未插桩)构建下的空实现:CPU 预算钉测照常
// 执行,生产预算 DefaultGenerateTimeout 的 20 倍余量钉不动。配对文件与
// 让位理由见 racebudget_on_test.go。
package content

import "testing"

// skipCPUBudgetOnRace 在未插桩构建中不作为。
func skipCPUBudgetOnRace(t *testing.T) {
	t.Helper()
}
