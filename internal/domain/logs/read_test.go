package logs

// read_test.go — journal 读面钉测（naslo-uty.11）：构造期 fail-closed、
// scope/unit/level/limit/时间窗的 typed 词表拒绝、helper payload 的精确
// 形状（units/lines=limit+1/until 独占边界自减 1µs）、页数学（最新在前、
// 页哨兵、nextUntil 游标）、partial 透传、wire 决策逐字透传。

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/helper"
)

// fakeCaller 记录收到的 payload 并回放脚本化结果。
type fakeCaller struct {
	calls []helper.JournalPayload
	raw   json.RawMessage
	err   error
}

func (f *fakeCaller) Call(_ context.Context, _ string, payload any) (json.RawMessage, error) {
	p := payload.(helper.JournalPayload)
	f.calls = append(f.calls, p)
	return f.raw, f.err
}

// journalResult 渲染 helper journal.read 的结果 wire 形（时间正序进，
// 与真实 Parse 输出同形——最新在前）。
func journalResult(partial bool, entries ...[2]string) json.RawMessage {
	list := make([]helper.JournalEntry, 0, len(entries))
	for _, e := range entries {
		list = append(list, helper.JournalEntry{TS: e[0], Message: e[1]})
	}
	out, _ := json.Marshal(helper.JournalReadResult{Entries: list, Partial: partial})
	return out
}

func testReader(t *testing.T, caller Caller, managed ManagedUnits) *Reader {
	t.Helper()
	r, err := NewReader(ReaderDeps{
		Caller:  caller,
		Units:   []string{"nasd.service", "nas-helper.service"},
		Managed: managed,
	})
	if err != nil {
		t.Fatalf("NewReader: %v", err)
	}
	return r
}

func TestNewReaderFailClosed(t *testing.T) {
	caller := &fakeCaller{}
	for name, deps := range map[string]ReaderDeps{
		"no caller":   {Units: []string{"nasd.service"}},
		"no units":    {Caller: caller},
		"dup units":   {Caller: caller, Units: []string{"nasd.service", "nasd.service"}},
		"bad unit":    {Caller: caller, Units: []string{"nasd"}},
		"non-service": {Caller: caller, Units: []string{"x.timer"}},
	} {
		if _, err := NewReader(deps); !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Fatalf("%s: err = %v, want typed SCHEMA_INVALID", name, err)
		}
	}
}

func TestReadVocabularyGates(t *testing.T) {
	caller := &fakeCaller{raw: journalResult(false)}
	r := testReader(t, caller, func(context.Context) ([]string, error) {
		return []string{"smbd.service"}, nil
	})
	cases := []struct {
		name string
		q    Query
		code errs.Code
	}{
		{"unknown scope", Query{Scope: "host"}, errs.CodeSchemaInvalid},
		{"empty scope", Query{}, errs.CodeSchemaInvalid},
		{"nas unit not own", Query{Scope: ScopeNAS, Unit: "smbd.service"}, errs.CodeNotFound},
		{"bad level", Query{Scope: ScopeNAS, Level: "verbose"}, helper.CodeHelperGateRefused},
		{"negative limit", Query{Scope: ScopeNAS, Limit: -1}, errs.CodeSchemaInvalid},
		{"limit over budget", Query{Scope: ScopeNAS, Limit: 201}, errs.CodeSchemaInvalid},
		{"from not canonical", Query{Scope: ScopeNAS, From: "2026-10-07 00:00:00"}, errs.CodeSchemaInvalid},
		{"until not canonical", Query{Scope: ScopeNAS, Until: "not-a-time"}, errs.CodeSchemaInvalid},
		{"managed requires unit", Query{Scope: ScopeManaged}, errs.CodeSchemaInvalid},
		{"managed unit shape", Query{Scope: ScopeManaged, Unit: "x.timer"}, errs.CodeSchemaInvalid},
		{"managed unit unlisted", Query{Scope: ScopeManaged, Unit: "nginx.service"}, errs.CodeNotFound},
	}
	for _, c := range cases {
		_, err := r.Read(context.Background(), c.q)
		if !errs.Is(err, c.code) {
			t.Fatalf("%s: err = %v, want typed %s", c.name, err, c.code)
		}
	}
	if len(caller.calls) != 0 {
		t.Fatalf("helper called %d times behind the gates, want 0", len(caller.calls))
	}
}

// TestReadManagedAbsent:端口缺席 = 托管范围诚实缺席（DEPENDENCY_BLOCKED），
// 不是空页不是猜测。
func TestReadManagedAbsent(t *testing.T) {
	caller := &fakeCaller{raw: journalResult(false)}
	r, err := NewReader(ReaderDeps{Caller: caller, Units: []string{"nasd.service"}})
	if err != nil {
		t.Fatalf("NewReader: %v", err)
	}
	_, err = r.Read(context.Background(), Query{Scope: ScopeManaged, Unit: "smbd.service"})
	if !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("err = %v, want typed DEPENDENCY_BLOCKED", err)
	}
	if len(caller.calls) != 0 {
		t.Fatal("the helper must not be called when the managed source is absent")
	}
}

// TestReadNasPayloadPins:helper payload 逐字段钉死——units 目标集、
// lines=limit+1 页哨兵、until 自减 1µs（--until 含端→独占）、priority
// 透传。
func TestReadNasPayloadPins(t *testing.T) {
	caller := &fakeCaller{raw: journalResult(false)}
	r := testReader(t, caller, nil)
	_, err := r.Read(context.Background(), Query{
		Scope: ScopeNAS,
		Level: "err",
		From:  "2026-10-07T00:00:00.000000000Z",
		Until: "2026-10-07T16:26:39.620391000Z",
		Limit: 50,
	})
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if len(caller.calls) != 1 {
		t.Fatalf("calls = %d, want 1", len(caller.calls))
	}
	p := caller.calls[0]
	// 无 unit 过滤 = 全部自持 unit 合并流。
	if len(p.Units) != 2 || p.Units[0] != "nasd.service" || p.Units[1] != "nas-helper.service" {
		t.Fatalf("units = %q, want both own units", p.Units)
	}
	if p.Lines != 51 {
		t.Fatalf("lines = %d, want limit+1 = 51", p.Lines)
	}
	if p.Priority != "err" {
		t.Fatalf("priority = %q", p.Priority)
	}
	if p.Since != "2026-10-07T00:00:00.000000+00:00" {
		t.Fatalf("since = %q", p.Since)
	}
	// 游标独占边界：620391000Z → until 620390（自减 1µs，微秒定形）。
	if p.Until != "2026-10-07T16:26:39.620390+00:00" {
		t.Fatalf("until = %q, want the cursor minus 1µs", p.Until)
	}

	// unit 过滤收窄到单 unit。
	caller.calls = nil
	if _, err := r.Read(context.Background(), Query{Scope: ScopeNAS, Unit: "nas-helper.service"}); err != nil {
		t.Fatalf("Read(unit filter): %v", err)
	}
	if u := caller.calls[0].Units; len(u) != 1 || u[0] != "nas-helper.service" {
		t.Fatalf("filtered units = %q", u)
	}
}

// TestReadPageMath:页数学——最新在前、页哨兵折 hasMore、nextUntil 取页
// 内最旧一行的 At（canonical UTC）；epoch 微秒 → canonical UTC 折算。
func TestReadPageMath(t *testing.T) {
	// helper 结果已按最新在前（Parse 翻转后）；三行 + limit=2 →
	// hasMore=true，裁掉最旧一行，游标 = 第二行（1791390155383042 →
	// 2026-10-07T16:22:35.383042000Z）。
	caller := &fakeCaller{raw: journalResult(false,
		[2]string{"1791390155383042", "newest"},
		[2]string{"1791390154955275", "middle"},
		[2]string{"1791390150000000", "oldest"},
	)}
	r := testReader(t, caller, nil)
	page, err := r.Read(context.Background(), Query{Scope: ScopeNAS, Limit: 2})
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if !page.HasMore {
		t.Fatal("three fetched rows at limit 2 must report hasMore")
	}
	if len(page.Entries) != 2 {
		t.Fatalf("entries = %d, want 2", len(page.Entries))
	}
	if page.Entries[0].Message != "newest" || page.Entries[1].Message != "middle" {
		t.Fatalf("entries = %+v, want newest first", page.Entries)
	}
	wantAt := "2026-10-07T16:22:35.383042000Z"
	if page.Entries[0].At != wantAt {
		t.Fatalf("at = %q, want canonical UTC %q (epoch micros folded)", page.Entries[0].At, wantAt)
	}
	if page.NextUntil != page.Entries[1].At {
		t.Fatalf("nextUntil = %q, want the oldest in-page at %q", page.NextUntil, page.Entries[1].At)
	}
	if page.Partial {
		t.Fatal("an intact page must not be partial")
	}

	// 恰好一页：无 hasMore、无游标。
	caller.raw = journalResult(false, [2]string{"1791390155383042", "a"}, [2]string{"1791390154955275", "b"})
	page, err = r.Read(context.Background(), Query{Scope: ScopeNAS, Limit: 2})
	if err != nil {
		t.Fatalf("Read(exact page): %v", err)
	}
	if page.HasMore || page.NextUntil != "" {
		t.Fatalf("exact page = hasMore %v nextUntil %q, want false/empty", page.HasMore, page.NextUntil)
	}

	// 空页。
	caller.raw = journalResult(false)
	page, err = r.Read(context.Background(), Query{Scope: ScopeNAS})
	if err != nil {
		t.Fatalf("Read(empty): %v", err)
	}
	if len(page.Entries) != 0 || page.HasMore {
		t.Fatalf("empty page = %+v", page)
	}
}

// TestReadPartialPropagation:helper 截断声明透传——页不完整是如实陈述，
// 此时应答不化妆成完整页。
func TestReadPartialPropagation(t *testing.T) {
	caller := &fakeCaller{raw: journalResult(true, [2]string{"1791390155383042", "kept"})}
	r := testReader(t, caller, nil)
	page, err := r.Read(context.Background(), Query{Scope: ScopeNAS})
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if !page.Partial {
		t.Fatal("the helper's partial declaration must propagate")
	}
}

// TestReadWireDecisionsPassThrough:helper 的 wire 决策逐字透传——journal
// 族未注册 = 本宿主没有日志查看能力（typed unknown-action，不折空页）。
func TestReadWireDecisionsPassThrough(t *testing.T) {
	refusal := errs.E(helper.CodeActionUnknown,
		`action "journal.read" is not registered on this helper`, "decision", "ACTION_UNKNOWN")
	caller := &fakeCaller{err: refusal}
	r := testReader(t, caller, nil)
	_, err := r.Read(context.Background(), Query{Scope: ScopeNAS})
	if !errs.Is(err, helper.CodeActionUnknown) {
		t.Fatalf("err = %v, want the unknown-action refusal verbatim", err)
	}

	// 结果形状破坏 = 通道契约破坏，typed INTERNAL（坏数据不化妆）。
	caller.err = nil
	caller.raw = json.RawMessage(`{"entries":"not-a-list"}`)
	_, err = r.Read(context.Background(), Query{Scope: ScopeNAS})
	if !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("err = %v, want typed INTERNAL for a corrupt result", err)
	}

	// 结果条目时间戳走样 = 同上（不猜 0）。
	caller.raw = journalResult(false, [2]string{"12x3", "corrupt"})
	_, err = r.Read(context.Background(), Query{Scope: ScopeNAS})
	if !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("err = %v, want typed INTERNAL for a corrupt timestamp", err)
	}
}

// TestReadManagedScope:managed 范围的会员裁决与单 unit payload——端口
// 逐次取，在册才放行。
func TestReadManagedScope(t *testing.T) {
	caller := &fakeCaller{raw: journalResult(false, [2]string{"1791390155383042", "line"})}
	managedCalls := 0
	failNext := false
	r := testReader(t, caller, func(context.Context) ([]string, error) {
		managedCalls++
		if failNext {
			return nil, errs.E(errs.CodeInternal, "managed source exploded")
		}
		return []string{"smbd.service", "nfs-kernel-server.service"}, nil
	})
	page, err := r.Read(context.Background(), Query{Scope: ScopeManaged, Unit: "smbd.service"})
	if err != nil {
		t.Fatalf("Read(managed): %v", err)
	}
	if len(caller.calls) != 1 || len(caller.calls[0].Units) != 1 || caller.calls[0].Units[0] != "smbd.service" {
		t.Fatalf("payload units = %+v, want exactly the requested managed unit", caller.calls)
	}
	if page.Scope != ScopeManaged || page.Unit != "smbd.service" {
		t.Fatalf("page = %+v", page)
	}
	if managedCalls != 1 {
		t.Fatalf("managed port calls = %d, want 1 (fresh read, no cache)", managedCalls)
	}
	// 端口失败如实上抛，不折空集放行。
	failNext = true
	_, err = r.Read(context.Background(), Query{Scope: ScopeManaged, Unit: "smbd.service"})
	if !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("err = %v, want the managed-source failure verbatim", err)
	}
}

// TestRenderMicroLayoutPinned:渲染布局与 helper 门同一拼写（对齐钉测:
// helper 不 import 领域,两侧钉同一形状字符串——helper journalTimeShape
// 的 regex 必须接受本包渲染的每个值）。
func TestRenderMicroLayoutPinned(t *testing.T) {
	t0 := time.Date(2026, 10, 7, 16, 26, 39, 620391000, time.UTC)
	got := renderMicro(t0)
	if got != "2026-10-07T16:26:39.620391+00:00" {
		t.Fatalf("renderMicro = %q", got)
	}
	// 纳秒截断到微秒（journal 分辨率）。
	if got := renderMicro(time.Date(2026, 1, 1, 0, 0, 0, 999, time.UTC)); !strings.HasSuffix(got, "T00:00:00.000000+00:00") {
		t.Fatalf("renderMicro(nanos) = %q", got)
	}
}
