package restic

// timeouts_test.go — naslo-w3ed2 装配旋钮钉测(2026-11-18 代裁决:装配旋钮
// 路线,默认维持 1h 不放大)。
//
// 背景:ClassBackup/ClassRestore/ClassDump 的 Timeout 此前硬编码 time.Hour,
// 大容量首量备份/慢 USB/WAN 的单次合法耗时 >1h 时被 EXEC_TIMEOUT 确定性
// 击杀,永远无法成功。裁决:把这三个批量类的预算变成装配传参(默认仍 1h),
// 装配层断言「>0 且不过分小」,非法值 typed 拒绝;argv/环境/cancel-safety
// 等其余类形状仍是编译期不可改的(最小侵入,不推翻 classSpecs)。
//
// 钉住三件事:
//  1. 默认仍是 1h;
//  2. 注入非默认值在注册表读回生效(其余类不受影响);
//  3. 非法值(0/负/过小)typed SCHEMA_INVALID 拒绝且注册表零改动。

import (
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/executil"
)

// TestDefaultBulkClassTimeoutsAreOneHour 钉默认不放大:三个批量类仍是
// 1h,其余类保持各自既有预算(防「顺手改大」或「顺手统一」)。
func TestDefaultBulkClassTimeoutsAreOneHour(t *testing.T) {
	specs := classSpecs("/bin/true")
	byName := map[string]time.Duration{}
	for _, c := range specs {
		byName[c.Name] = c.Timeout
	}
	for _, name := range []string{ClassBackup, ClassRestore, ClassDump} {
		if got := byName[name]; got != time.Hour {
			t.Fatalf("%s default timeout = %s, want 1h (裁决:默认不放大)", name, got)
		}
	}
	if got := byName[ClassPrune]; got != 4*time.Hour {
		t.Fatalf("prune timeout = %s, want the unchanged 4h", got)
	}
	if got := byName[ClassCheck]; got != 30*time.Minute {
		t.Fatalf("check timeout = %s, want the unchanged 30m", got)
	}
}

// TestRegisterClassesWithTimeoutsAppliesInjectedBudget 钉旋钮生效:注入
// 非默认值后注册表读回新值,其余类的预算零变化。
func TestRegisterClassesWithTimeoutsAppliesInjectedBudget(t *testing.T) {
	if resticBin == "" {
		t.Skip("restic binary not available")
	}
	want := ClassTimeouts{Backup: 3 * time.Hour, Restore: 2*time.Hour + 30*time.Minute, Dump: 90 * time.Minute}
	if err := RegisterClassesWithTimeouts(resticBin, want); err != nil {
		t.Fatalf("RegisterClassesWithTimeouts: %v", err)
	}
	t.Cleanup(func() {
		if err := RegisterClassesWithTimeouts(resticBin, DefaultClassTimeouts()); err != nil {
			t.Fatalf("restore default timeouts: %v", err)
		}
	})
	for name, timeout := range map[string]time.Duration{
		ClassBackup: want.Backup, ClassRestore: want.Restore, ClassDump: want.Dump,
	} {
		c, ok := executil.Lookup(name)
		if !ok {
			t.Fatalf("class %s is not registered", name)
		}
		if c.Timeout != timeout {
			t.Fatalf("%s timeout = %s, want the injected %s", name, c.Timeout, timeout)
		}
	}
	if c, _ := executil.Lookup(ClassPrune); c.Timeout != 4*time.Hour {
		t.Fatalf("prune timeout = %s, want the unchanged 4h (the knob is scoped to the three bulk classes)", c.Timeout)
	}
}

// TestRegisterClassesWithTimeoutsRejectsInvalid 钉非法值 typed 拒绝且零
// 改动:0、负数、低于下限的预算都是 SCHEMA_INVALID;拒绝后注册表仍是
// 注入前的值(拒绝不是半应用)。
func TestRegisterClassesWithTimeoutsRejectsInvalid(t *testing.T) {
	if resticBin == "" {
		t.Skip("restic binary not available")
	}
	if err := RegisterClassesWithTimeouts(resticBin, DefaultClassTimeouts()); err != nil {
		t.Fatalf("baseline register: %v", err)
	}
	before, _ := executil.Lookup(ClassBackup)
	cases := []struct {
		name  string
		param ClassTimeouts
	}{
		{"zero backup", ClassTimeouts{Backup: 0, Restore: time.Hour, Dump: time.Hour}},
		{"negative restore", ClassTimeouts{Backup: time.Hour, Restore: -time.Minute, Dump: time.Hour}},
		{"too small dump", ClassTimeouts{Backup: time.Hour, Restore: time.Hour, Dump: MinBulkClassTimeout - time.Second}},
		{"all zero", ClassTimeouts{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := RegisterClassesWithTimeouts(resticBin, tc.param)
			if !errs.Is(err, errs.CodeSchemaInvalid) {
				t.Fatalf("invalid timeouts = %v, want typed SCHEMA_INVALID", err)
			}
			after, _ := executil.Lookup(ClassBackup)
			if after.Timeout != before.Timeout {
				t.Fatalf("rejected reconfiguration changed the registry: %s -> %s", before.Timeout, after.Timeout)
			}
		})
	}
}

// TestClassTimeoutsValidateFloor 钉下限语义本身(纯函数):恰好等于下限
// 合法,低于一秒都非法;错误是 typed 且带字段名。
func TestClassTimeoutsValidateFloor(t *testing.T) {
	ok := ClassTimeouts{Backup: MinBulkClassTimeout, Restore: time.Hour, Dump: time.Hour}
	if err := ok.Validate(); err != nil {
		t.Fatalf("floor-equal timeouts = %v, want nil", err)
	}
	bad := ClassTimeouts{Backup: time.Hour, Restore: time.Hour, Dump: MinBulkClassTimeout - 1}
	err := bad.Validate()
	if !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("below-floor timeouts = %v, want typed SCHEMA_INVALID", err)
	}
}
