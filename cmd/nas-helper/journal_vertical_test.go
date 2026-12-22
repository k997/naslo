package main

// journal 动作族的本机竖切（naslo-uty.11；真 Client → 真 Server
// （execRunner spawn）→ 真 journalctl）：原则 9「后端行为差异实机钉死」
// 的进程级钉子——argv 渲染、词形门、json 行解析、最新在前不变量全走真
// 实链路。家族语义（词表/三态/截断）的确定性钉在 internal/helper 的
// fake-runner 钉测；本竖切钉「真实 journalctl 的行为承诺」：
//
//   - 不存在的合法 unit = 空 stdout + exit 0（空页，不是错误；本机
//     journalctl/systemd 实测 2026-10-07）；
//   - 真实读取（本用户可见 journal）成功返回且条目时间戳严格不增（最新
//     在前不变量，与条数无关）；
//   - 非法 unit 词形 = typed 门拒绝（不 spawn）。
//
// 环境门：宿主无 journalctl 跳过（与 verticalIP/lookBin 同姿势）。VM 实
// 机腿（trixie 真机 root、系统 journal 全量读取、nasd/nas-helper unit
// 实名）归 tests/vm 后续票（本票禁改 tests/vm/**，票注如实登记）。

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strconv"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/helper"
)

func verticalJournalctl(t *testing.T) string {
	t.Helper()
	for _, p := range []string{"/usr/bin/journalctl", "/usr/sbin/journalctl"} {
		if fi, err := os.Stat(p); err == nil && fi.Mode().IsRegular() && fi.Mode().Perm()&0o111 != 0 {
			return p
		}
	}
	t.Skip("no journalctl binary on this host")
	return ""
}

func TestJournalFamilyVerticalSlice(t *testing.T) {
	bin := verticalJournalctl(t)

	registry := helper.NewRegistry()
	if _, err := registry.RegisterJournalFamily(helper.JournalTools{JournalctlTool: bin}); err != nil {
		t.Fatalf("register: %v", err)
	}
	socket := t.TempDir() + "/helper.sock"
	srv, err := helper.Serve(helper.ServerConfig{
		SocketPath: socket,
		AllowUIDs:  []int{os.Getuid()},
		Registry:   registry,
		Runner:     execRunner{},
		Audit:      func(string) {},
	})
	if err != nil {
		t.Fatalf("serve: %v", err)
	}
	defer srv.Close()

	client := helper.NewClient(socket)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// 词形门先行：timer 不是 service 词形，typed 门拒绝（零 spawn）。
	_, err = client.Call(ctx, helper.ActionJournalRead, helper.JournalPayload{
		Units: []string{"naslo-vertical.timer"}, Lines: 1,
	})
	var gate *errs.Error
	if !errors.As(err, &gate) || gate.Code != helper.CodeHelperGateRefused {
		t.Fatalf("timer unit err = %v, want typed HELPER_GATE_REFUSED", err)
	}

	// 空页契约：合法词形 + 保证缺席的 unit = exit 0 空结果，不是错误。
	raw, err := client.Call(ctx, helper.ActionJournalRead, helper.JournalPayload{
		Units: []string{"naslo-vertical-absent-unit.service"}, Lines: 5,
	})
	if err != nil {
		t.Fatalf("absent-unit read err = %v, want an empty page (journalctl exits 0 on no matches)", err)
	}
	var empty helper.JournalReadResult
	if err := json.Unmarshal(raw, &empty); err != nil {
		t.Fatalf("absent-unit result %s: %v", raw, err)
	}
	if len(empty.Entries) != 0 {
		t.Fatalf("absent unit returned %d entries, want 0", len(empty.Entries))
	}

	// 正腿不变量：真实读取（当前用户可见 journal 的本用户 service unit）
	// 成功返回；条数随宿主而异，但渲染序必须严格不增（最新在前）。
	units := []string{"user@" + strconv.Itoa(os.Getuid()) + ".service"}
	raw, err = client.Call(ctx, helper.ActionJournalRead, helper.JournalPayload{
		Units: units, Lines: 32,
	})
	if err != nil {
		t.Fatalf("real read err = %v", err)
	}
	var page helper.JournalReadResult
	if err := json.Unmarshal(raw, &page); err != nil {
		t.Fatalf("real read result %s: %v", raw, err)
	}
	prev := int64(-1)
	for i, e := range page.Entries {
		ts, perr := strconv.ParseInt(e.TS, 10, 64)
		if perr != nil {
			t.Fatalf("entry %d timestamp %q is not epoch micros", i, e.TS)
		}
		if prev >= 0 && ts > prev {
			t.Fatalf("entry %d timestamp %d is newer than its predecessor %d: newest-first invariant broken", i, ts, prev)
		}
		prev = ts
	}
	t.Logf("real read of %v returned %d entries (partial=%v); invariant holds", units, len(page.Entries), page.Partial)
}
