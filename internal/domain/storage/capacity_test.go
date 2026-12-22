// 容量水位判定测试(可复用清单 #10 的原测试移植):字节与 inode 水位独立
// 判定,单轴耗尽保持可区分;缺失事实是 Unknown——不是零,更不是推断的
// 健康;恢复走新鲜观测加滞回门。0-total 后端≠耗尽(不可观察≠已降级)。
// 纯判定测试——无数据库、无观察源、无时钟。
package storage

import (
	"strings"
	"testing"
)

// mountsOf 构造一个挂载的容量事实集(带读到的零 I/O 错误计数)。
func mountsOf(availBytes, totalBytes, freeInodes, totalInodes int64) []ObservedMountSpace {
	io := int64(0)
	return []ObservedMountSpace{{
		BytesAvail: availBytes, BytesTotal: totalBytes,
		InodesFree: freeInodes, InodesTotal: totalInodes,
		IOErrors: &io,
	}}
}

// TestReadBytesAxisWatermarks:字节轴低于进入水位即 BREACH,只有回到恢复
// 阈值之上才读 CLEAR,带内是自己的状态(滞回的输入半)。
func TestReadBytesAxisWatermarks(t *testing.T) {
	w := SpaceWatermarks{BytesWatermarkPct: 10, InodesWatermarkPct: 5, RecoverMarginPct: 5, RecoveryConfirmations: 3}
	const total = 1000

	cases := []struct {
		name       string
		avail      int64
		wantState  spaceReading
		wantReason string
	}{
		{"breach below enter watermark", 50, readingBreach, "BYTES_WATERMARK_BREACHED"},
		{"in-band above enter", 120, readingInBand, "WITHIN_HYSTERESIS_BAND"},
		{"clear at recovery threshold", 150, readingClear, "ABOVE_RECOVER_WATERMARK"},
		{"clear well above", 500, readingClear, "ABOVE_RECOVER_WATERMARK"},
	}
	for _, tc := range cases {
		got := ReadBytesAxis(mountsOf(tc.avail, total, 500, 1000), w)
		if got.Reading != tc.wantState || got.Reason != tc.wantReason {
			t.Errorf("%s: reading = %s/%s, want %s/%s", tc.name, got.Reading, got.Reason, tc.wantState, tc.wantReason)
		}
		if got.Detail == "" || !strings.Contains(got.Detail, "bytes available") {
			t.Errorf("%s: detail = %q, want the concrete figures", tc.name, got.Detail)
		}
	}
}

// TestReadBytesAxisReservedFloor:绝对保留地板独立于百分比触发 BREACH,且
// 退出需要地板加上滞回带——只回到地板不算恢复。
func TestReadBytesAxisReservedFloor(t *testing.T) {
	w := SpaceWatermarks{BytesWatermarkPct: 10, InodesWatermarkPct: 5, RecoverMarginPct: 5,
		ReservedBytes: 600, RecoveryConfirmations: 3}
	// 40% 空闲——远高于百分比水位,低于地板。
	got := ReadBytesAxis(mountsOf(400, 1000, 500, 1000), w)
	if got.Reading != readingBreach || got.Reason != "BYTES_RESERVED_BREACHED" {
		t.Fatalf("reading = %s/%s, want BREACH/BYTES_RESERVED_BREACHED", got.Reading, got.Reason)
	}
	// 恰好在地板上:不退出(地板单独不是恢复)。
	got = ReadBytesAxis(mountsOf(600, 1000, 500, 1000), w)
	if got.Reading != readingInBand {
		t.Fatalf("at exactly the floor: reading = %s, want IN_BAND (floor alone is not recovery)", got.Reading)
	}
	// 地板+滞回带之上:CLEAR。
	got = ReadBytesAxis(mountsOf(655, 1000, 500, 1000), w)
	if got.Reading != readingClear {
		t.Fatalf("above floor+band: reading = %s, want CLEAR", got.Reading)
	}
}

// TestReadInodesAxisIndependentOfBytes:inode 单独耗尽在 inode 轴读 False
// 而字节轴保持 True——"byte/inode 单独耗尽"必须保持可区分,从不合并成一
// 个空间结论。
func TestReadInodesAxisIndependentOfBytes(t *testing.T) {
	w := SpaceWatermarks{BytesWatermarkPct: 10, InodesWatermarkPct: 5, RecoverMarginPct: 5, RecoveryConfirmations: 3}
	// 字节健康(30%),inode 耗尽(3% 空闲)。
	g := mountsOf(300, 1000, 30, 1000)
	if got := ReadBytesAxis(g, w); got.Reading != readingClear {
		t.Fatalf("byte axis = %s/%s, want CLEAR", got.Reading, got.Reason)
	}
	inodes := ReadInodesAxis(g, w)
	if inodes.Reading != readingBreach || inodes.Reason != "INODES_WATERMARK_BREACHED" {
		t.Fatalf("inode axis = %s/%s, want BREACH/INODES_WATERMARK_BREACHED", inodes.Reading, inodes.Reason)
	}
	// 镜像:字节耗尽,inode 健康。
	g = mountsOf(30, 1000, 300, 1000)
	if got := ReadBytesAxis(g, w); got.Reading != readingBreach {
		t.Fatalf("byte axis = %s/%s, want BREACH", got.Reading, got.Reason)
	}
	if got := ReadInodesAxis(g, w); got.Reading != readingClear {
		t.Fatalf("inode axis = %s/%s, want CLEAR", got.Reading, got.Reason)
	}
}

// TestSpaceAxesUnknownNotHealthy:缺失事实是 Unknown,各有各的 reason——
// statfs 失败(总数 0)与空挂载集对健康不置一词;不报告 inode 计数的后端
// (0-total)不是耗尽(不可观察≠已降级)。
func TestSpaceAxesUnknownNotHealthy(t *testing.T) {
	w := SpaceWatermarks{BytesWatermarkPct: 10, InodesWatermarkPct: 5, RecoverMarginPct: 5, RecoveryConfirmations: 3}

	t.Run("statfs failed on the only mount", func(t *testing.T) {
		g := []ObservedMountSpace{{}} // 无 statfs 事实:两轴总数 0
		for name, got := range map[string]SpaceReading{
			"bytes":  ReadBytesAxis(g, w),
			"inodes": ReadInodesAxis(g, w),
		} {
			if got.Reading != readingUnknown || got.Reason != "SPACE_UNOBSERVED" {
				t.Errorf("%s axis = %s/%s, want UNKNOWN/SPACE_UNOBSERVED", name, got.Reading, got.Reason)
			}
			if got.State() != FactUnknown {
				t.Errorf("%s axis State() = %s, want Unknown", name, got.State())
			}
		}
	})

	t.Run("no observed mount", func(t *testing.T) {
		for name, got := range map[string]SpaceReading{
			"bytes":  ReadBytesAxis(nil, w),
			"inodes": ReadInodesAxis(nil, w),
		} {
			if got.Reading != readingUnknown || got.Reason != "NO_OBSERVED_MOUNT" {
				t.Errorf("%s axis = %s/%s, want UNKNOWN/NO_OBSERVED_MOUNT", name, got.Reading, got.Reason)
			}
		}
	})

	t.Run("backend reports no inodes", func(t *testing.T) {
		g := mountsOf(500, 1000, 0, 0)
		if got := ReadInodesAxis(g, w); got.Reading != readingUnknown || got.Reason != "SPACE_UNOBSERVED" {
			t.Fatalf("inode axis = %s/%s, want UNKNOWN (a 0-total backend is unreporting, not exhausted)", got.Reading, got.Reason)
		}
	})
}

// TestBytesAxisFoldAcrossMounts:多挂载折叠纪律——确证的 BREACH 不被其他
// 挂载的事实缺席覆盖(Unknown 只填缺席,不覆盖观测);无确证故障时,判不
// 了的挂载把轴降为 Unknown;任何挂载确证 BREACH 即定案。
func TestBytesAxisFoldAcrossMounts(t *testing.T) {
	w := SpaceWatermarks{BytesWatermarkPct: 10, RecoverMarginPct: 5, RecoveryConfirmations: 3}
	const total = 1000

	// 一挂载确证 BREACH、另一挂载事实缺席:确证的故障保持 False。
	g := []ObservedMountSpace{{BytesAvail: 500, BytesTotal: total}, {BytesAvail: 50, BytesTotal: total}}
	if got := ReadBytesAxis(g, w); got.Reading != readingBreach {
		t.Fatalf("breach + missing = %s/%s, want BREACH (unknown never overrides an observed fact)", got.Reading, got.Reason)
	}
	// 一个健康读数 + 一个判不了的挂载:轴整体不可证明 → Unknown。
	g = []ObservedMountSpace{{BytesAvail: 500, BytesTotal: total}, {}}
	if got := ReadBytesAxis(g, w); got.Reading != readingUnknown || got.Reason != "SPACE_UNOBSERVED" {
		t.Fatalf("clear + missing = %s/%s, want UNKNOWN/SPACE_UNOBSERVED", got.Reading, got.Reason)
	}
	// 后挂载确证 BREACH:同样定案(任一挂载确证即 BREACH)。
	g = []ObservedMountSpace{{BytesAvail: 50, BytesTotal: total}, {BytesAvail: 500, BytesTotal: total}}
	if got := ReadBytesAxis(g, w); got.Reading != readingBreach {
		t.Fatalf("missing-first + breach = %s/%s, want BREACH", got.Reading, got.Reason)
	}
}

// TestSpaceGateHysteresis(滞回的恢复半):BREACH 立即生效;故障在册后恢复
// 恰好需要 N 次连续 CLEAR;一次 UNKNOWN 打断连续计数(连续正常要求真实观
// 测到的健康);IN_BAND 让故障保持在册。
func TestSpaceGateHysteresis(t *testing.T) {
	w := SpaceWatermarks{BytesWatermarkPct: 10, RecoverMarginPct: 5, RecoveryConfirmations: 3}
	const total = 1000

	clear := ReadBytesAxis(mountsOf(500, total, 1, 1), w)
	breach := ReadBytesAxis(mountsOf(50, total, 1, 1), w)
	inBand := ReadBytesAxis(mountsOf(120, total, 1, 1), w)
	unknown := SpaceReading{Reading: readingUnknown, Reason: "SPACE_UNOBSERVED", Detail: "no facts"}

	g := &SpaceGate{}
	// 健康历史:无故障在册——CLEAR 立即发布 True。
	if f := g.Apply(clear, false, 3); f.State != FactTrue {
		t.Fatalf("clear without fault = %s/%s, want True", f.State, f.Reason)
	}
	// BREACH:立即 False,streak 清零。
	if f := g.Apply(breach, true, 3); f.State != FactFalse || f.Reason != "BYTES_WATERMARK_BREACHED" {
		t.Fatalf("breach = %s/%s, want immediate False", f.State, f.Reason)
	}
	// 恢复:CLEAR #1、#2 保持 False(RECOVERY_PENDING,细节带计数),#3 解除。
	f1 := g.Apply(clear, true, 3)
	if f1.State != FactFalse || f1.Reason != "RECOVERY_PENDING" || !strings.Contains(f1.Detail, "1 of 3") {
		t.Fatalf("recovery #1 = %s/%s/%q, want False RECOVERY_PENDING (1 of 3)", f1.State, f1.Reason, f1.Detail)
	}
	f2 := g.Apply(clear, true, 3)
	if f2.State != FactFalse || !strings.Contains(f2.Detail, "2 of 3") {
		t.Fatalf("recovery #2 = %s/%s/%q, want False RECOVERY_PENDING (2 of 3)", f2.State, f2.Reason, f2.Detail)
	}
	// 一次未知观测打断连续计数并发布 Unknown——不是旧故障,也不是健康。
	if f := g.Apply(unknown, true, 3); f.State != FactUnknown {
		t.Fatalf("unknown during recovery = %s/%s, want Unknown", f.State, f.Reason)
	}
	if f := g.Apply(clear, true, 3); !strings.Contains(f.Detail, "1 of 3") {
		t.Fatalf("streak must restart after Unknown: %q", f.Detail)
	}
	// IN_BAND 让故障保持在册(尚未回到恢复阈值之上)。
	if f := g.Apply(inBand, true, 3); f.State != FactFalse || f.Reason != "RECOVERY_PENDING" {
		t.Fatalf("in-band during fault = %s/%s, want False RECOVERY_PENDING", f.State, f.Reason)
	}
	// 三次连续 CLEAR 解除故障。
	for i := 1; i <= 2; i++ {
		if f := g.Apply(clear, true, 3); f.State != FactFalse {
			t.Fatalf("recovery clear #%d = %s, want False", i, f.State)
		}
	}
	if f := g.Apply(clear, true, 3); f.State != FactTrue || f.Reason != "ABOVE_RECOVER_WATERMARK" {
		t.Fatalf("recovery complete = %s/%s, want True ABOVE_RECOVER_WATERMARK", f.State, f.Reason)
	}
	// 故障解除后,CLEAR 再次立即发布 True。
	if f := g.Apply(clear, false, 3); f.State != FactTrue {
		t.Fatalf("healthy steady state = %s/%s, want True", f.State, f.Reason)
	}
}

// TestSpaceGateInBandWithoutFault:未破进入水位地下行进带不是故障——从未
// BREACH 过的空间保持 True。
func TestSpaceGateInBandWithoutFault(t *testing.T) {
	inBand := SpaceReading{Reading: readingInBand, Reason: "WITHIN_HYSTERESIS_BAND", Detail: "d"}
	g := &SpaceGate{}
	if f := g.Apply(inBand, false, 3); f.State != FactTrue {
		t.Fatalf("in-band without fault = %s/%s, want True", f.State, f.Reason)
	}
}

// TestIOErrorsObserved 钉死 I/O 错误事实:读到的正数确证,读到的零是健康
// 事实,读不到的计数(nil)确证不了任何东西(Unknown 既不断言也不解除),
// 空集同样确证不了。
func TestIOErrorsObserved(t *testing.T) {
	pos := int64(3)
	zero := int64(0)

	if IOErrorsObserved(nil) {
		t.Fatal("empty mount set must not confirm I/O errors")
	}
	g := mountsOf(500, 1000, 1, 1)
	g[0].IOErrors = &zero
	if IOErrorsObserved(g) {
		t.Fatal("zero counter must not confirm I/O errors")
	}
	g[0].IOErrors = &pos
	if !IOErrorsObserved(g) {
		t.Fatal("positive counter must confirm I/O errors")
	}
	g[0].IOErrors = nil
	if IOErrorsObserved(g) {
		t.Fatal("unread counter must not confirm I/O errors (Unknown, not a fault)")
	}
}

// TestDefaultSpaceWatermarks:默认水位集是保守占位(占位校准待证据),保留
// 地板默认禁用;WithDefaults 补齐部分配置的零值字段而不覆盖显式值——部分
// 配置不得静默关闭某条约束。
func TestDefaultSpaceWatermarks(t *testing.T) {
	d := DefaultSpaceWatermarks()
	if d.BytesWatermarkPct != 10 || d.InodesWatermarkPct != 5 || d.RecoverMarginPct != 5 || d.RecoveryConfirmations != 3 {
		t.Fatalf("default watermarks = %+v", d)
	}
	if d.ReservedBytes != 0 {
		t.Fatalf("reserved floor default = %d, want 0 (disabled unless the profile sets it)", d.ReservedBytes)
	}
	// 零值选项集补成完整默认集。
	filled := SpaceWatermarks{}.WithDefaults()
	if filled != d {
		t.Fatalf("WithDefaults on zero set = %+v, want %+v", filled, d)
	}
	// 显式值逐字携带,其余字段补默认。
	custom := SpaceWatermarks{BytesWatermarkPct: 20, ReservedBytes: 4096}.WithDefaults()
	if custom.BytesWatermarkPct != 20 || custom.ReservedBytes != 4096 {
		t.Fatalf("configured watermarks = %+v, want the explicit values carried", custom)
	}
	if custom.InodesWatermarkPct != 5 || custom.RecoverMarginPct != 5 || custom.RecoveryConfirmations != 3 {
		t.Fatalf("partially configured watermarks = %+v, want the remaining bounds filled", custom)
	}
}
