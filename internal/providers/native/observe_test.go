package native

// observe_test.go — 观察面钉测：真实 systemctl 输出逐字钉在 testdata
// （来源：Arch 宿主 systemd 262，2026-10-07 实测捕获——system 总线
// mpd/docker 与 user 总线瞬态 unit naslo-pin-failed（已清理））。词是
// 事实：词表内逐字呈现，词表外/通道缺席如实 Known=false，不猜。

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"naslo/internal/errs"
	"naslo/internal/executil"
)

// cannedRun 按 (class, args) 查表返回 canned Result（testdata 的真实输
// 出 + 实测退出码）。
type cannedRun map[string]executil.Result

func (c cannedRun) run(_ context.Context, class string, args []string, _ []string) (executil.Result, error) {
	key := class + " " + args[len(args)-1]
	res, ok := c[key]
	if !ok {
		return executil.Result{}, errs.E(executil.CodeClassUnregistered,
			"canned run: no fixture for "+key)
	}
	return res, nil
}

func mustRead(t *testing.T, name string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatalf("read testdata %s: %v", name, err)
	}
	return string(raw)
}

// TestObserveRealWords:真实输出逐字呈现（词不折算、退出码事实保留）。
func TestObserveRealWords(t *testing.T) {
	run := cannedRun{
		// systemd 262 实测：is-active active → exit 0。
		ClassIsActive + " naslo-pin.service": {Stdout: []byte(mustRead(t, "is-active-active.txt")), ExitCode: 0},
		// 实测：is-active failed → exit 3。
		ClassIsActive + " naslo-pin2.service": {Stdout: []byte(mustRead(t, "is-active-failed.txt")), ExitCode: 3},
		// 实测：is-active 停着的 unit → "inactive" exit 3。
		ClassIsActive + " naslo-pin3.service": {Stdout: []byte(mustRead(t, "is-active-inactive.txt")), ExitCode: 3},
		ClassIsActive + " naslo-pin4.service": {Stdout: []byte(mustRead(t, "is-active-inactive.txt")), ExitCode: 3},
		// 实测：is-active 缺失 unit → 词仍打 "inactive" 但 exit 4——
		// not-found 是退出码携带的独立事实。
		ClassIsActive + " missing.service": {Stdout: []byte(mustRead(t, "is-active-inactive.txt")), ExitCode: 4},
		// 实测：is-enabled enabled/static/disabled/transient → exit 0/1。
		ClassIsEnabled + " naslo-pin.service":  {Stdout: []byte(mustRead(t, "is-enabled-enabled.txt")), ExitCode: 0},
		ClassIsEnabled + " naslo-pin2.service": {Stdout: []byte(mustRead(t, "is-enabled-static.txt")), ExitCode: 0},
		ClassIsEnabled + " naslo-pin3.service": {Stdout: []byte(mustRead(t, "is-enabled-disabled.txt")), ExitCode: 1},
		ClassIsEnabled + " naslo-pin4.service": {Stdout: []byte(mustRead(t, "is-enabled-transient.txt")), ExitCode: 1},
		// 实测：is-enabled 缺失 unit → "not-found" exit 4。
		ClassIsEnabled + " missing.service": {Stdout: []byte(mustRead(t, "is-enabled-notfound.txt")), ExitCode: 4},
	}
	cases := []struct {
		unit         string
		activeWord   string
		activeKnown  bool
		activeNoFU   bool
		enabledWord  string
		enabledKnown bool
	}{
		{"naslo-pin.service", "active", true, false, "enabled", true},
		{"naslo-pin2.service", "failed", true, false, "static", true},
		{"naslo-pin3.service", "inactive", true, false, "disabled", true},
		{"naslo-pin4.service", "inactive", true, false, "transient", true},
		{"missing.service", "inactive", true, true, "not-found", true},
	}
	for _, tc := range cases {
		obs, err := Observe(context.Background(), run.run, tc.unit)
		if err != nil {
			t.Fatalf("observe %s: %v", tc.unit, err)
		}
		if obs.Active.Word != tc.activeWord || obs.Active.Known != tc.activeKnown || obs.Active.NotFound != tc.activeNoFU {
			t.Fatalf("observe %s active = %+v, want word=%q known=%v notFound=%v", tc.unit, obs.Active, tc.activeWord, tc.activeKnown, tc.activeNoFU)
		}
		if obs.Enabled.Word != tc.enabledWord || !obs.Enabled.Known {
			t.Fatalf("observe %s enabled = %+v, want word=%q known", tc.unit, obs.Enabled, tc.enabledWord)
		}
		if obs.Enabled.NotFound != (tc.enabledWord == "not-found") {
			t.Fatalf("observe %s enabled NotFound = %v", tc.unit, obs.Enabled.NotFound)
		}
	}
}

// TestObserveHonestUnknown:通道缺席/词表外/多行输出 = Known=false 如实
// 上抛，绝不猜。
func TestObserveHonestUnknown(t *testing.T) {
	run := cannedRun{
		// 词表外的输出（宿主换了 systemd 方言/损坏）：不猜。
		ClassIsActive + " weird.service": {Stdout: []byte("status-42\n"), ExitCode: 9},
		// 多行输出：不可解析，拒绝猜。
		ClassIsActive + " multi.service": {Stdout: []byte("active\nWarning: bus\n"), ExitCode: 0},
	}
	missing := func(_ context.Context, class string, _ []string, _ []string) (executil.Result, error) {
		return executil.Result{}, errs.E(executil.CodeClassUnregistered, "systemctl absent: "+class)
	}
	for _, unit := range []string{"weird.service", "multi.service"} {
		obs, err := Observe(context.Background(), run.run, unit)
		if err != nil {
			t.Fatalf("observe %s: %v", unit, err)
		}
		if obs.Active.Known || obs.Active.Word == "" || obs.Active.Detail == "" {
			t.Fatalf("observe %s must be honest-unknown, got %+v", unit, obs.Active)
		}
	}
	obs, err := Observe(context.Background(), missing, "any.service")
	if err != nil {
		t.Fatal(err)
	}
	if obs.Active.Known || obs.Active.Detail == "" || obs.Enabled.Known {
		t.Fatalf("a dead channel must read unknown on both axes, got %+v", obs)
	}
}

// TestObserveUnitWordGate:词形门在 spawn 前 typed 拒绝（与 helper 同一
// 单一定义源——非法 unit 名永远到不了 systemctl）。
func TestObserveUnitWordGate(t *testing.T) {
	spawned := false
	run := func(context.Context, string, []string, []string) (executil.Result, error) {
		spawned = true
		return executil.Result{}, nil
	}
	for _, unit := range []string{"", "no-suffix", "../escape.service", "with space.service", "flag-shaped.service\n"} {
		if _, err := Observe(context.Background(), run, unit); !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Fatalf("observe %q err = %v, want SCHEMA_INVALID", unit, err)
		}
	}
	if spawned {
		t.Fatal("a refused unit name must never reach the spawn leg")
	}
}

// TestRegisterClassesIdempotent:类注册幂等（重复注册不炸，缺席工具不注
// 册——诚实缺席）。
func TestRegisterClassesIdempotent(t *testing.T) {
	fake := t.TempDir() + "/systemctl"
	if err := os.WriteFile(fake, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	first := RegisterClasses(Tools{Systemctl: fake})
	if len(first) != 3 {
		t.Fatalf("first registration = %v, want all three observation classes (is-active/is-enabled/unit-type)", first)
	}
	again := RegisterClasses(Tools{Systemctl: fake})
	if len(again) != 0 {
		t.Fatalf("re-registration must be idempotent (class names already present), got %v", again)
	}
	if none := RegisterClasses(Tools{}); none != nil {
		t.Fatalf("absent tool registers nothing, got %v", none)
	}
	// 双钉自检：builder/policy 漂移在启动即炸（正常形状不炸）。
	CheckClassShape()
}

func TestRegisterClassesRejectsDifferentBinary(t *testing.T) {
	current, ok := executil.Lookup(ClassIsActive)
	if !ok {
		RegisterClasses(Tools{Systemctl: filepath.Join(t.TempDir(), "systemctl-first")})
		current, ok = executil.Lookup(ClassIsActive)
	}
	if !ok {
		t.Fatal("first systemctl registration is missing")
	}
	other := filepath.Join(t.TempDir(), "systemctl-second")
	if current.Bin == other {
		t.Fatal("test requires a different binary path")
	}
	defer func() {
		r := recover()
		if r == nil || !strings.Contains(fmt.Sprint(r), "already registered for binary") {
			t.Fatalf("different-binary registration panic = %v, want explicit binary conflict", r)
		}
	}()
	RegisterClasses(Tools{Systemctl: other})
}
