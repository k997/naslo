//go:build race

// racebudget_on_test.go — race 插桩下的 CPU 预算钉测腿让位(naslo-4zxr
// Phase 5 race 腿取证):本包的编码预算钉测(TestThumbnailLargeImageEncoding
// Budget)把生产预算 DefaultGenerateTimeout 钉在「未插桩的产品代码路径」
// 上,基准 ~0.5s、20 倍余量;-race 插桩令解码→CatmullRom→PNG 编码慢化一
// 个数量级,预算在插桩下必然击穿——这不是产品回归,是量测对象错了。跳过
// 是诚实降级:SKIP 带原因可见,预算钉测在默认腿(make check)原样生效;
// 扩预算才是掩盖(会松动生产预算钉)。storage 包的同类依据见 Makefile
// test-race 注释。
package content

import "testing"

// skipCPUBudgetOnRace 在 race 插桩构建中跳过 CPU 时间预算断言。
func skipCPUBudgetOnRace(t *testing.T) {
	t.Helper()
	t.Skip("CPU 编码预算在 -race 插桩下不可评估(解码+重采样+编码慢化一个数量级);预算钉测随默认腿生效")
}
