package helper

// network.rollback 三动作钉测(naslo-dz8.2):argv 渲染纯函数逐词钉死、
// digest/delay 词形门、schedule 的「脚本在场」pre-spawn 门(安排并确认
// 可执行——登记时点证明)、query 的 stdout 解析按实机钉死的输出形状
// (systemd 257,env -i,2026-10-07 nas-a 实测)。注册边界(缺工具/缺根
// 不注册)照 network 族先例。

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"naslo/internal/errs"
)

const rollbackTestDigest = "00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff"

// fakeSysdBins 在临时目录造可执行的假 systemctl/systemd-run。
func fakeSysdBins(t *testing.T) (string, string) {
	t.Helper()
	dir := t.TempDir()
	mk := func(name string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
			t.Fatalf("write fake %s: %v", name, err)
		}
		return path
	}
	return mk("systemctl"), mk("systemd-run")
}

// rollbackTestRegistry 装好族与脚本产物的公共柄。
func rollbackTestRegistry(t *testing.T) (*Registry, string, string, string) {
	t.Helper()
	systemctl, systemdRun := fakeSysdBins(t)
	root := t.TempDir()
	r := NewRegistry()
	if _, err := r.RegisterRollbackFamily(RollbackTools{
		SystemctlTool: systemctl, SystemdRunTool: systemdRun, Root: root,
	}); err != nil {
		t.Fatalf("register: %v", err)
	}
	return r, root, systemctl, systemdRun
}

// TestRollbackArgvRenderers:argv 渲染纯函数逐词钉死(唯一拼写来源;
// 领域侧钉测消费同一组函数)。stop 只停 timer、query 三属性定序。
func TestRollbackArgvRenderers(t *testing.T) {
	d := "ab" + rollbackTestDigest[2:]
	cases := []struct {
		name string
		got  []string
		want []string
	}{
		{"schedule", RollbackScheduleArgs(d, 300, DefaultRollbackRoot+"/"+d+".sh"),
			[]string{"--unit=naslo-net-rollback-" + d, "--on-active=300s", "/bin/sh",
				DefaultRollbackRoot + "/" + d + ".sh"}},
		{"cancel stops only the timer", RollbackCancelArgs(d),
			[]string{"stop", "naslo-net-rollback-" + d + ".timer"}},
		{"query three props ordered", RollbackQueryArgs(d),
			[]string{"show", "naslo-net-rollback-" + d + ".timer",
				"-p", "LoadState", "-p", "ActiveState", "-p", "SubState"}},
	}
	for _, c := range cases {
		if !reflect.DeepEqual(c.got, c.want) {
			t.Errorf("%s: argv = %v, want %v", c.name, c.got, c.want)
		}
	}
	// 路径/单元名派生单一来源。
	if got, want := RollbackScriptPath("/rb", d), "/rb/"+d+".sh"; got != want {
		t.Errorf("script path = %q, want %q", got, want)
	}
	if got, want := RollbackOutcomePath("/rb", d), "/rb/"+d+".outcome"; got != want {
		t.Errorf("outcome path = %q, want %q", got, want)
	}
	if got, want := RollbackTimerUnit(d), "naslo-net-rollback-"+d+".timer"; got != want {
		t.Errorf("timer unit = %q, want %q", got, want)
	}
}

// TestRegisterRollbackFamily:注册边界。
func TestRegisterRollbackFamily(t *testing.T) {
	t.Run("empty root registers nothing", func(t *testing.T) {
		r := NewRegistry()
		got, err := r.RegisterRollbackFamily(RollbackTools{SystemctlTool: "/bin/true", SystemdRunTool: "/bin/true"})
		if err != nil || len(got) != 0 || len(r.Types()) != 0 {
			t.Errorf("empty root: got=%v err=%v types=%v, want no registration", got, err, r.Types())
		}
	})
	t.Run("missing tools register nothing", func(t *testing.T) {
		r := NewRegistry()
		got, err := r.RegisterRollbackFamily(RollbackTools{
			SystemctlTool: "/nonexistent/systemctl", SystemdRunTool: "/nonexistent/systemd-run",
			Root: "/tmp/rollback-root",
		})
		if err != nil || len(got) != 0 || len(r.Types()) != 0 {
			t.Errorf("missing tools: got=%v err=%v types=%v, want no registration", got, err, r.Types())
		}
	})
	t.Run("relative root is a boot error", func(t *testing.T) {
		r := NewRegistry()
		_, err := r.RegisterRollbackFamily(RollbackTools{
			SystemctlTool: "/bin/true", SystemdRunTool: "/bin/true", Root: "relative/root",
		})
		var e *errs.Error
		if !errors.As(err, &e) || e.Code != CodeHelperConfigInvalid {
			t.Errorf("relative root = %v, want %s", err, CodeHelperConfigInvalid)
		}
	})
	t.Run("all three actions register", func(t *testing.T) {
		r, _, _, _ := rollbackTestRegistry(t)
		// Types() 是排序后的机器可查陈述(registry 契约)。
		want := []string{ActionRollbackCancel, ActionRollbackQuery, ActionRollbackSchedule}
		if !reflect.DeepEqual(r.Types(), want) {
			t.Errorf("types = %v, want %v", r.Types(), want)
		}
	})
}

// TestRollbackRootOverlapIsBootRefusal 钉住 naslo-ahx4 的注册期裁决:
// file.write 根是回退根的祖先(或相等)时,通用写面就能覆写
// <rollback-root>/<digest>.sh,定时单元到期以 root 执行——重开
// naslo-ktgq 收闭的威胁(词表门外落任意脚本字节)。这类交叠是启动
// 配置错误,typed HELPER_CONFIG_INVALID 拒绝,与 fstab 交叠裁决同向
// 同果、与注册顺序无关(生产顺序 cmd/nas-helper:rollback 先注册)。
// deploy_write_root_test.go 的字面检查(单元文件不把 DefaultRollbackRoot
// 拼进 -write-root)只拒逐字形状,本钉测拒路径包含关系。
func TestRollbackRootOverlapIsBootRefusal(t *testing.T) {
	assertConfigRefusal := func(t *testing.T, err error) {
		t.Helper()
		var e *errs.Error
		if !errors.As(err, &e) || e.Code != CodeHelperConfigInvalid {
			t.Fatalf("overlapping roots err = %v, want %s", err, CodeHelperConfigInvalid)
		}
	}
	t.Run("rollback registered first, ancestor write root is a boot refusal", func(t *testing.T) {
		r := NewRegistry()
		if _, err := r.RegisterRollbackFamily(RollbackTools{
			SystemctlTool: "/bin/true", SystemdRunTool: "/bin/true", Root: DefaultRollbackRoot,
		}); err != nil {
			t.Fatalf("rollback registration: %v", err)
		}
		// /var/lib 是部署缺省回退根(naslo-2lq3:root 属主祖先链)的祖先。
		_, err := r.RegisterFileWriteFamily([]string{"/var/lib"})
		assertConfigRefusal(t, err)
	})
	t.Run("equal roots are a boot refusal (same covering shape)", func(t *testing.T) {
		r := NewRegistry()
		if _, err := r.RegisterRollbackFamily(RollbackTools{
			SystemctlTool: "/bin/true", SystemdRunTool: "/bin/true", Root: DefaultRollbackRoot,
		}); err != nil {
			t.Fatalf("rollback registration: %v", err)
		}
		_, err := r.RegisterFileWriteFamily([]string{DefaultRollbackRoot})
		assertConfigRefusal(t, err)
	})
	t.Run("write registered first, covering rollback root is still a boot refusal (order-independent)", func(t *testing.T) {
		r := NewRegistry()
		if _, err := r.RegisterFileWriteFamily([]string{"/var/lib"}); err != nil {
			t.Fatalf("file.write registration: %v", err)
		}
		_, err := r.RegisterRollbackFamily(RollbackTools{
			SystemctlTool: "/bin/true", SystemdRunTool: "/bin/true", Root: DefaultRollbackRoot,
		})
		assertConfigRefusal(t, err)
	})
	// 不相交(生产 flag 形状)与严格嵌套都放行:回退脚本只落回退根直下,
	// 严格位于回退根内部的写根触不到它们(谓词的精确边界,不是全禁)。
	t.Run("disjoint roots register (production flag shape)", func(t *testing.T) {
		r := NewRegistry()
		if _, err := r.RegisterRollbackFamily(RollbackTools{
			SystemctlTool: "/bin/true", SystemdRunTool: "/bin/true", Root: DefaultRollbackRoot,
		}); err != nil {
			t.Fatalf("rollback registration: %v", err)
		}
		if _, err := r.RegisterFileWriteFamily([]string{"/etc/systemd/network"}); err != nil {
			t.Fatalf("disjoint write root err = %v, want registration to succeed", err)
		}
	})
	t.Run("write root strictly inside the rollback root registers", func(t *testing.T) {
		r := NewRegistry()
		if _, err := r.RegisterRollbackFamily(RollbackTools{
			SystemctlTool: "/bin/true", SystemdRunTool: "/bin/true", Root: DefaultRollbackRoot,
		}); err != nil {
			t.Fatalf("rollback registration: %v", err)
		}
		if _, err := r.RegisterFileWriteFamily([]string{DefaultRollbackRoot + "/nested"}); err != nil {
			t.Fatalf("nested write root err = %v, want registration to succeed", err)
		}
	})
}

// TestRollbackScheduleAction:词形门 + 内容词表门/受控落盘 + spawn 计划。
func TestRollbackScheduleAction(t *testing.T) {
	r, root, _, systemdRun := rollbackTestRegistry(t)
	entry, ok := r.lookup(ActionRollbackSchedule)
	if !ok {
		t.Fatal("network.rollback.schedule not registered")
	}

	t.Run("happy payload renders the pinned argv", func(t *testing.T) {
		raw, _ := json.Marshal(RollbackSchedulePayload{
			Digest: rollbackTestDigest, DelaySeconds: 300,
			Content: []byte(validRollbackScript(root, rollbackTestDigest)),
		})
		eff, err := entry.prepare(raw)
		if err != nil {
			t.Fatalf("prepare: %v", err)
		}
		if eff.spawn == nil || eff.spawn.Tool != systemdRun {
			t.Fatalf("spawn plan = %+v, want the registered systemd-run bin", eff.spawn)
		}
		if !reflect.DeepEqual(eff.spawn.Args,
			RollbackScheduleArgs(rollbackTestDigest, 300, RollbackScriptPath(root, rollbackTestDigest))) {
			t.Errorf("argv = %v", eff.spawn.Args)
		}
	})

	t.Run("content-less payload is refused (fail-closed)", func(t *testing.T) {
		// 脚本字节只能随 payload 进来:缺席内容 = 登记前提不成立,零
		// spawn(naslo-ktgq:调用方对回退根零写通道)。
		raw, _ := json.Marshal(RollbackSchedulePayload{Digest: rollbackTestDigest, DelaySeconds: 300})
		_, err := entry.prepare(raw)
		var e *errs.Error
		if !errors.As(err, &e) || e.Code != CodeHelperGateRefused || e.Details["reason"] != ReasonRollbackScriptContentInvalid {
			t.Fatalf("content-less err = %v, want gate refuse %s", err, ReasonRollbackScriptContentInvalid)
		}
	})

	t.Run("digest and delay word gates", func(t *testing.T) {
		cases := []struct {
			name   string
			digest string
			delay  int
			reason string
		}{
			{"uppercase digest", "AB" + rollbackTestDigest[2:], 300, ReasonRollbackDigestInvalid},
			{"short digest", rollbackTestDigest[:63], 300, ReasonRollbackDigestInvalid},
			{"non-hex digest", "zz" + rollbackTestDigest[2:], 300, ReasonRollbackDigestInvalid},
			{"delay below floor", rollbackTestDigest, MinRollbackDelaySeconds - 1, ReasonRollbackDelayOutOfRange},
			{"delay above ceiling", rollbackTestDigest, MaxRollbackDelaySeconds + 1, ReasonRollbackDelayOutOfRange},
		}
		for _, c := range cases {
			raw, _ := json.Marshal(RollbackSchedulePayload{
				Digest: c.digest, DelaySeconds: c.delay,
				Content: []byte(validRollbackScript(root, rollbackTestDigest)),
			})
			_, err := entry.prepare(raw)
			var e *errs.Error
			if !errors.As(err, &e) || e.Code != CodeHelperGateRefused || e.Details["reason"] != c.reason {
				t.Errorf("%s: err = %v, want gate refuse %s", c.name, err, c.reason)
			}
		}
		// 边界值放行(门是闭区间;内容为合法词形脚本)。
		for _, d := range []int{MinRollbackDelaySeconds, MaxRollbackDelaySeconds} {
			raw, _ := json.Marshal(RollbackSchedulePayload{
				Digest: rollbackTestDigest, DelaySeconds: d,
				Content: []byte(validRollbackScript(root, rollbackTestDigest)),
			})
			if _, err := entry.prepare(raw); err != nil {
				t.Errorf("delay %d: prepare = %v, want pass", d, err)
			}
		}
	})

	t.Run("unknown payload field refused", func(t *testing.T) {
		if _, err := entry.prepare(json.RawMessage(`{"digest":"` + rollbackTestDigest + `","delaySeconds":300,"evil":1}`)); err == nil {
			t.Error("unknown payload field must be refused")
		}
	})
}

// TestRollbackScheduleIdempotentInstall 是 naslo-riqx 的红测：同 digest
// 二次登记(B≠A 但词表内合法——词表只把 out= 行绑定 digest,ip 行内容自由)
// 会先把已登记脚本改写成 B、再被 systemd-run 的「already loaded」拒绝——
// pending timer 到期执行的是 B，击穿「登记后到触发前不可被调用方改写」
// (actions_rollback.go:26-31 与 domain/network/rollback_helper.go:44 的
// 承诺)。期望：GATE_REFUSED 且磁盘 D.sh 逐字节仍为 A(零写盘)；同内容
// 重发成功(幂等)。
func TestRollbackScheduleIdempotentInstall(t *testing.T) {
	r, root, _, _ := rollbackTestRegistry(t)
	entry, ok := r.lookup(ActionRollbackSchedule)
	if !ok {
		t.Fatal("network.rollback.schedule not registered")
	}
	scriptA := validRollbackScript(root, rollbackTestDigest)
	// B：词表内合法、A≠B——仅 ip 行的地址值不同(out= 行仍绑定本 digest)。
	scriptB := strings.ReplaceAll(scriptA, "192.168.79.10", "192.168.79.11")
	if scriptB == scriptA {
		t.Fatal("test bug: script B must differ from A inside the vocabulary")
	}
	path := RollbackScriptPath(root, rollbackTestDigest)
	payload := func(content string) []byte {
		raw, _ := json.Marshal(RollbackSchedulePayload{
			Digest: rollbackTestDigest, DelaySeconds: 300, Content: []byte(content),
		})
		return raw
	}

	// schedule(D,A)：首登记成功，脚本落盘为 A。
	if _, err := entry.prepare(payload(scriptA)); err != nil {
		t.Fatalf("first schedule(D,A): %v", err)
	}
	// schedule(D,B)：必须 typed 拒绝且零写盘。
	_, err := entry.prepare(payload(scriptB))
	var e *errs.Error
	if !errors.As(err, &e) || e.Code != CodeHelperGateRefused || e.Details["reason"] != ReasonRollbackScriptConflict {
		t.Fatalf("schedule(D,B) err = %v, want %s/%s (同 digest 改写已登记脚本必须拒绝)", err, CodeHelperGateRefused, ReasonRollbackScriptConflict)
	}
	got, rerr := os.ReadFile(path)
	if rerr != nil || !bytes.Equal(got, []byte(scriptA)) {
		t.Fatalf("disk %s = %q (err %v), want script A byte-for-byte (拒绝时零写盘)", path, got, rerr)
	}
	// schedule(D,A) 重发：同内容幂等放行。
	if _, err := entry.prepare(payload(scriptA)); err != nil {
		t.Fatalf("idempotent resend of schedule(D,A): %v", err)
	}
	// 登记位上的非常规文件(符号链接)拒绝:幂等腿没有受控写,非 helper
	// 落盘的形状不得滑进 systemd-run 的执行面。
	if err := os.Remove(path); err != nil {
		t.Fatalf("remove installed script for the symlink leg: %v", err)
	}
	if err := os.Symlink(filepath.Join(root, "elsewhere"), path); err != nil {
		t.Fatalf("plant symlink at the script path: %v", err)
	}
	_, err = entry.prepare(payload(scriptA))
	var se *errs.Error
	if !errors.As(err, &se) || se.Code != CodeHelperGateRefused || se.Details["reason"] != ReasonPathSymlink {
		t.Fatalf("symlinked script path err = %v, want %s/%s", err, CodeHelperGateRefused, ReasonPathSymlink)
	}
}

// TestRollbackCancelQueryActions:cancel 的 spawn 计划与 query 的读解析。
func TestRollbackCancelQueryActions(t *testing.T) {
	r, _, _, _ := rollbackTestRegistry(t)

	t.Run("cancel renders stop on the timer unit", func(t *testing.T) {
		entry, _ := r.lookup(ActionRollbackCancel)
		raw, _ := json.Marshal(RollbackDigestPayload{Digest: rollbackTestDigest})
		eff, err := entry.prepare(raw)
		if err != nil {
			t.Fatalf("prepare: %v", err)
		}
		if !reflect.DeepEqual(eff.spawn.Args, RollbackCancelArgs(rollbackTestDigest)) {
			t.Errorf("argv = %v, want %v", eff.spawn.Args, RollbackCancelArgs(rollbackTestDigest))
		}
	})

	t.Run("query parses the pinned pending shape", func(t *testing.T) {
		// nas-a 实测(systemd 257,env -i):pending 的三行形状。
		got, err := ParseRollbackTimerState("LoadState=loaded\nActiveState=active\nSubState=waiting\n")
		if err != nil {
			t.Fatalf("parse pending: %v", err)
		}
		want := RollbackTimerState{Pending: true, LoadState: "loaded", SubState: "waiting"}
		if got.(RollbackTimerState) != want {
			t.Errorf("pending = %+v, want %+v", got, want)
		}
	})

	t.Run("query parses the pinned not-found shape", func(t *testing.T) {
		// 触发/撤销后的 GC 形状(实机钉定:show 仍 exit 0)。
		got, err := ParseRollbackTimerState("LoadState=not-found\nActiveState=inactive\nSubState=dead\n")
		if err != nil {
			t.Fatalf("parse not-found: %v", err)
		}
		if got.(RollbackTimerState).Pending {
			t.Errorf("not-found parsed as pending: %+v", got)
		}
	})

	t.Run("query refuses shapes outside the pin", func(t *testing.T) {
		for _, bad := range []string{
			"",
			"ActiveState=active\n",
			"LoadState=masked\nActiveState=inactive\nSubState=dead\n",
			"garbage line\n",
		} {
			if _, err := ParseRollbackTimerState(bad); err == nil {
				t.Errorf("parse(%q) = nil error, want refusal", bad)
			}
		}
	})

	t.Run("query action wires the read parse", func(t *testing.T) {
		entry, _ := r.lookup(ActionRollbackQuery)
		raw, _ := json.Marshal(RollbackDigestPayload{Digest: rollbackTestDigest})
		eff, err := entry.prepare(raw)
		if err != nil {
			t.Fatalf("prepare: %v", err)
		}
		if eff.spawn == nil || eff.spawn.Read == nil {
			t.Fatal("query must declare the read parse (stdout is the result)")
		}
		if _, err := eff.spawn.Read.Parse("LoadState=loaded\nActiveState=active\nSubState=waiting\n"); err != nil {
			t.Errorf("wired parse rejected the pinned shape: %v", err)
		}
	})
}
