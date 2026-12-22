package storage

// capacity_reserved_test.go — ReservedBytes 显式零语义的钉测(2026-10-07
// 审查项 6)。
//
// 字段注释历来承诺「0 是明确的关」,而 WithDefaults 曾对零值 ReservedBytes
// 回填默认集——当前默认恰为 0 所以潜伏(回填是 no-op),一旦默认集给出
// 非零保留量,显式关掉保留地板的 profile 会被静默改写。裁决(2026-10-07):
// WithDefaults 从不回填 ReservedBytes——零值=不保留,显式语义;想要保留量
// 的调用方(DefaultSpaceWatermarks 的消费者)显式填。
//
// 钉测说明:潜伏缺陷在当前默认下无可观察行为差(改前/改后均绿),本钉测
// 钉死所选语义——若未来默认集给出非零保留量且回填复活,零值断言即红。

import "testing"

// TestWithDefaultsNeverBackfillsReservedBytes — ReservedBytes 是零值回填的
// 唯一例外:显式零逐字携带(=不保留),显式非零同样逐字携带,而其余字段的
// 「零值补默认」语义保持不变(与例外形成对照,防止整段回填被一并删掉)。
func TestWithDefaultsNeverBackfillsReservedBytes(t *testing.T) {
	// 显式零:不保留地板;即使 DefaultSpaceWatermarks 将来给出非零默认,
	// 未配置的零也不得被改写(0 是明确的关,不是待补的缺口)。
	if got := (SpaceWatermarks{}).WithDefaults(); got.ReservedBytes != 0 {
		t.Fatalf("WithDefaults rewrote an unset ReservedBytes to %d: 0 is the explicit off, never a to-be-defaulted gap", got.ReservedBytes)
	}
	// 显式非零:逐字携带。
	const explicit = int64(1) << 30
	if got := (SpaceWatermarks{ReservedBytes: explicit}).WithDefaults(); got.ReservedBytes != explicit {
		t.Fatalf("WithDefaults rewrote an explicit ReservedBytes: got %d, want %d", got.ReservedBytes, explicit)
	}
	// 对照:其余字段仍然零值补默认(部分配置不得静默关闭某条约束)。
	filled := (SpaceWatermarks{}).WithDefaults()
	d := DefaultSpaceWatermarks()
	if filled.BytesWatermarkPct != d.BytesWatermarkPct ||
		filled.InodesWatermarkPct != d.InodesWatermarkPct ||
		filled.RecoverMarginPct != d.RecoverMarginPct ||
		filled.RecoveryConfirmations != d.RecoveryConfirmations {
		t.Fatalf("WithDefaults stopped filling the pct/confirmation gaps: %+v (default %+v)", filled, d)
	}
}
