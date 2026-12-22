package system

// diskwarn_test.go — 磁盘预警判定面钉测(naslo-uty.12):阈值归一(缺省/
// 可配/0 不是配置)、触发与不触发的边界(≥ 含等号)、0 是读数不是特判
// (virtio 真机钉样事实)、诚实缺席(nil 轴不判定不报警)。纯函数直喂,
// 判定词汇与 diskwarn.go 文件头的实机词面证据链一一对应。

import (
	"testing"
)

// diskWarnReading 构造判定钉测用的读数。
func diskWarnReading(temp *float64, health *bool) DiskReading {
	return DiskReading{Device: "/dev/sda", Temperature: temp, HealthPassed: health}
}

func floatP(v float64) *float64 { return &v }
func boolP(v bool) *bool        { return &v }

// TestDiskWarnThresholdDefaultsPinned:零值与负值回落缺省(0°C 是合法读
// 数,不能兼作「立即告警」的配置);显式配置逐字生效。
func TestDiskWarnThresholdDefaultsPinned(t *testing.T) {
	for _, tc := range []struct {
		name string
		in   DiskWarnThresholds
		want float64
	}{
		{"zero value falls back to default", DiskWarnThresholds{}, DefaultWarnTempC},
		{"negative falls back to default", DiskWarnThresholds{TempC: -5}, DefaultWarnTempC},
		{"explicit threshold honored", DiskWarnThresholds{TempC: 45}, 45},
	} {
		if got := tc.in.EffectiveTempC(); got != tc.want {
			t.Fatalf("%s: effective = %v, want %v", tc.name, got, tc.want)
		}
	}
}

// TestDiskWarnTemperatureEdgePinned:温度轴的触发/不触发判定——阈值边
// 界含等号;缺省阈值 60 之下不触发;0 是读数,参与比较、不特判(60 缺
// 省下 0 不超阈,不是「缺席」也不是「永远告警」)。
func TestDiskWarnTemperatureEdgePinned(t *testing.T) {
	for _, tc := range []struct {
		name     string
		reading  float64
		th       DiskWarnThresholds
		over     bool
		observed bool
	}{
		{"above default threshold triggers", 63, DiskWarnThresholds{}, true, true},
		{"exactly at threshold triggers (>=)", 60, DiskWarnThresholds{}, true, true},
		{"below default threshold does not", 59.5, DiskWarnThresholds{}, false, true},
		{"zero is a reading and does not trigger", 0, DiskWarnThresholds{}, false, true},
		{"configured threshold 45 triggers at 45", 45, DiskWarnThresholds{TempC: 45}, true, true},
		{"configured threshold 45 not at 44", 44, DiskWarnThresholds{TempC: 45}, false, true},
	} {
		j := JudgeDiskWarn(diskWarnReading(floatP(tc.reading), nil), tc.th)
		if !j.TempObserved {
			t.Fatalf("%s: TempObserved = false, want true", tc.name)
		}
		if j.TempOverThreshold != tc.over {
			t.Fatalf("%s: TempOverThreshold = %v, want %v", tc.name, j.TempOverThreshold, tc.over)
		}
		if j.TempC != tc.reading {
			t.Fatalf("%s: TempC = %v, want %v (逐字透传)", tc.name, j.TempC, tc.reading)
		}
		if j.ThresholdC != tc.th.EffectiveTempC() {
			t.Fatalf("%s: ThresholdC = %v, want %v", tc.name, j.ThresholdC, tc.th.EffectiveTempC())
		}
	}
}

// TestDiskWarnHealthEdgePinned:SMART 属性恶化的判定词面 = 设备自评
// FAIL(passed=false);PASSED 是可观察的反面事实(恢复证据)。
func TestDiskWarnHealthEdgePinned(t *testing.T) {
	j := JudgeDiskWarn(diskWarnReading(nil, boolP(false)), DiskWarnThresholds{})
	if !j.HealthObserved || !j.HealthFailed {
		t.Fatalf("passed=false: observed=%v failed=%v, want true/true", j.HealthObserved, j.HealthFailed)
	}
	j = JudgeDiskWarn(diskWarnReading(nil, boolP(true)), DiskWarnThresholds{})
	if !j.HealthObserved || j.HealthFailed {
		t.Fatalf("passed=true: observed=%v failed=%v, want true/false", j.HealthObserved, j.HealthFailed)
	}
}

// TestDiskWarnAbsenceIsHonest:轴缺席(nil)= 判定缺席——不超阈、不恶
// 化、不冒充观察;缺席原因照抄 Detail(诊断面)。两轴全缺席的判定两族
// 都静默,这正是「无 SMART 能力设备诚实缺席不报警」的判定词汇。
func TestDiskWarnAbsenceIsHonest(t *testing.T) {
	j := JudgeDiskWarn(DiskReading{Device: "/dev/sda", Detail: "smartctl exited 2: Permission denied"}, DiskWarnThresholds{})
	if j.TempObserved || j.TempOverThreshold {
		t.Fatalf("absent temperature axis judged: observed=%v over=%v (缺席不是告警)", j.TempObserved, j.TempOverThreshold)
	}
	if j.HealthObserved || j.HealthFailed {
		t.Fatalf("absent health axis judged: observed=%v failed=%v (缺席不是告警)", j.HealthObserved, j.HealthFailed)
	}
	if j.Detail != "smartctl exited 2: Permission denied" {
		t.Fatalf("detail %q not carried through", j.Detail)
	}
}
