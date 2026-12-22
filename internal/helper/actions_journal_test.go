package helper

// actions_journal_test.go — journal.read 动作族钉测（naslo-uty.11）：
// payload 词形门（units 非空 + svc 族同款 unit 词形 + 行数预算 + 定形
// UTC + 优先级封闭词表，拒绝 token 逐条钉死）、argv 唯一拼写来源、注册
// 边界（缺工具整族不注册）、只读轴三态（exit 0+可解析=结果；非零退出=
// 观察到的读失败 INVOCATION_FAILED；不可收割=UNCERTAIN）、stdout 解析
// （最新在前翻转、截断前缀 partial、MESSAGE 字节数组 base64 投影）。
// 全链走真 Server+真 Client（fake runner 回放 journalctl stdout）。

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"naslo/internal/errs"
)

func fakeJournalctl(t *testing.T) string {
	t.Helper()
	return fakeTool(t, t.TempDir(), "journalctl")
}

// journalRegistry 装配只含 journal 族的注册表（返回工具路径供 argv 断言）。
func journalRegistry(t *testing.T) (*Registry, string) {
	t.Helper()
	r := NewRegistry()
	bin := fakeJournalctl(t)
	if registered, err := r.RegisterJournalFamily(JournalTools{JournalctlTool: bin}); err != nil || len(registered) != 1 {
		t.Fatalf("family registration = %v (%v)", registered, err)
	}
	return r, bin
}

// TestJournalPriorityVocabulary:词表封闭且排序（机器可查陈述）。
func TestJournalPriorityVocabulary(t *testing.T) {
	vocab := JournalPriorityVocabulary()
	want := []string{"alert", "crit", "debug", "emerg", "err", "info", "notice", "warning"}
	if !reflect.DeepEqual(vocab, want) {
		t.Fatalf("vocabulary = %v, want %v", vocab, want)
	}
	for _, p := range want {
		if err := ValidateJournalPriority(p); err != nil {
			t.Fatalf("ValidateJournalPriority(%q) = %v, want ok", p, err)
		}
	}
	for _, p := range []string{"", "ERR", "verbose", "6", "emerg..err"} {
		err := ValidateJournalPriority(p)
		if err == nil {
			t.Fatalf("ValidateJournalPriority(%q) = nil, want refusal", p)
		}
		assertGateRefusal(t, err, ReasonJournalPriorityInvalid)
	}
}

// TestJournalReadArgs:argv 唯一拼写来源——units 每单元一面 --unit 旗标，
// 可选旗标缺席不渲染，行数与输出形状恒在。
func TestJournalReadArgs(t *testing.T) {
	got := JournalReadArgs(JournalPayload{Units: []string{"nasd.service"}, Lines: 51})
	want := []string{"--unit=nasd.service", "--lines=51", "--output=json"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("args = %q, want %q", got, want)
	}
	got = JournalReadArgs(JournalPayload{
		Units:    []string{"nasd.service", "nas-helper.service"},
		Lines:    3,
		Since:    "2026-10-07T00:00:00.000000+00:00",
		Until:    "2026-10-07T16:26:39.620390+00:00",
		Priority: "err",
	})
	want = []string{
		"--unit=nasd.service", "--unit=nas-helper.service",
		"--priority=err",
		"--since=2026-10-07T00:00:00.000000+00:00",
		"--until=2026-10-07T16:26:39.620390+00:00",
		"--lines=3", "--output=json",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("args = %q, want %q", got, want)
	}
}

// TestRegisterJournalFamily:注册边界与门→只读 spawn 计划。
func TestRegisterJournalFamily(t *testing.T) {
	// 缺工具：整族不注册（诚实缺席，边界陈述保持诚实）。
	empty := NewRegistry()
	if registered, err := empty.RegisterJournalFamily(JournalTools{}); err != nil || registered != nil {
		t.Fatalf("absent tool family = %v (%v), want none", registered, err)
	}
	// 不存在的工具路径：同样不注册（resolveTool 缺文件 → ""）。
	missing := NewRegistry()
	if registered, err := missing.RegisterJournalFamily(JournalTools{JournalctlTool: "/nonexistent/journalctl"}); err != nil || registered != nil {
		t.Fatalf("missing tool family = %v (%v), want none", registered, err)
	}
	// 相对路径：配置形状错误，boot 拒绝。
	rel := NewRegistry()
	if _, err := rel.RegisterJournalFamily(JournalTools{JournalctlTool: "journalctl"}); err == nil {
		t.Fatal("a relative tool path must be a boot rejection")
	}

	r, bin := journalRegistry(t)
	entry, ok := r.lookup(ActionJournalRead)
	if !ok {
		t.Fatal("journal.read must be registered")
	}
	eff, err := entry.prepare([]byte(`{"units":["nasd.service","nas-helper.service"],"lines":51}`))
	if err != nil {
		t.Fatalf("prepare: %v", err)
	}
	if eff.spawn == nil {
		t.Fatal("journal.read must plan a spawn")
	}
	if eff.spawn.Tool != bin {
		t.Fatalf("spawn tool = %q, want %q", eff.spawn.Tool, bin)
	}
	wantArgs := []string{
		"--unit=nasd.service", "--unit=nas-helper.service",
		"--lines=51", "--output=json",
	}
	if !reflect.DeepEqual(eff.spawn.Args, wantArgs) {
		t.Fatalf("spawn args = %q, want %q", eff.spawn.Args, wantArgs)
	}
	if eff.spawn.Read == nil || eff.spawn.Read.Parse == nil {
		t.Fatal("journal.read must declare the read parse leg")
	}
	if eff.spawn.Timeout != journalFamilyTimeout {
		t.Fatalf("spawn timeout = %v, want %v", eff.spawn.Timeout, journalFamilyTimeout)
	}
	// 未知字段：形状拒绝（严格解码）。
	if _, err := entry.prepare([]byte(`{"units":["nasd.service"],"lines":1,"extra":1}`)); err == nil {
		t.Fatal("unknown payload field must be refused (strict decode)")
	}
}

// TestJournalFamilyGates:payload 词形门逐条钉死（token 封闭）。
func TestJournalFamilyGates(t *testing.T) {
	r, _ := journalRegistry(t)
	entry, ok := r.lookup(ActionJournalRead)
	if !ok {
		t.Fatal("journal.read must be registered")
	}
	cases := []struct {
		name   string
		packet string
		reason string
	}{
		{"empty units", `{"units":[],"lines":1}`, ReasonJournalUnitInvalid},
		{"non-service unit", `{"units":["x.timer"],"lines":1}`, ReasonJournalUnitInvalid},
		{"unit with slash", `{"units":["a/b.service"],"lines":1}`, ReasonJournalUnitInvalid},
		{"zero lines", `{"units":["nasd.service"],"lines":0}`, ReasonJournalLinesOutOfRange},
		{"lines over budget", `{"units":["nasd.service"],"lines":257}`, ReasonJournalLinesOutOfRange},
		{"since wrong shape", `{"units":["nasd.service"],"lines":1,"since":"2026-10-07 00:00:00 UTC"}`, ReasonJournalTimeInvalid},
		{"since impossible date", `{"units":["nasd.service"],"lines":1,"since":"2026-13-40T00:00:00.000000+00:00"}`, ReasonJournalTimeInvalid},
		{"until non-utc offset", `{"units":["nasd.service"],"lines":1,"until":"2026-10-07T00:00:00.000000+02:00"}`, ReasonJournalTimeInvalid},
		{"bad priority", `{"units":["nasd.service"],"lines":1,"priority":"verbose"}`, ReasonJournalPriorityInvalid},
	}
	for _, c := range cases {
		_, err := entry.prepare([]byte(c.packet))
		if err == nil {
			t.Fatalf("%s: prepare = nil error, want refusal", c.name)
		}
		assertGateRefusal(t, err, c.reason)
	}
	// 合法 full payload 过门。
	if _, err := entry.prepare([]byte(`{"units":["nasd.service","nas-helper.service"],"lines":1,"since":"2026-10-07T00:00:00.000000+00:00","until":"2026-10-07T16:26:39.620390+00:00","priority":"err"}`)); err != nil {
		t.Fatalf("valid full payload refused: %v", err)
	}
}

// TestJournalUnitsBound 是 naslo-bs4k 的钉测:units 数量上界(每 unit 渲染
// 一面 --unit= 旗标,1MiB 帧内可塞数万合法 unit 名全进 argv,超 ARG_MAX 时
// spawn 折确定失败——与 MaxJournalLines 的通道上限纪律对称)。域消费面
// (cmd/nasd wiring)scope=nas 当前用 2 个自持 unit、scope=managed 恒 1 个;
// 8 留余量。红测证据(修前):9 units 以词表内名字直接过门。
func TestJournalUnitsBound(t *testing.T) {
	r, _ := journalRegistry(t)
	entry, ok := r.lookup(ActionJournalRead)
	if !ok {
		t.Fatal("journal.read must be registered")
	}
	units := func(n int) string {
		names := make([]string, n)
		for i := range names {
			names[i] = fmt.Sprintf("u%d.service", i)
		}
		raw, _ := json.Marshal(JournalPayload{Units: names, Lines: 1})
		return string(raw)
	}
	_, err := entry.prepare([]byte(units(9)))
	assertGateRefusal(t, err, ReasonJournalUnitsOutOfRange)
	if _, err := entry.prepare([]byte(units(8))); err != nil {
		t.Fatalf("8 units must stay inside the bound: %v", err)
	}
}

// journalServer 起一个只含 journal 族的真服务端。
func journalServer(t *testing.T, inv Invocation, runErr error) (*fakeRunner, *Client) {
	t.Helper()
	r, _ := journalRegistry(t)
	runner := &fakeRunner{inv: inv, err: runErr}
	srv, err := Serve(ServerConfig{
		SocketPath: filepath.Join(t.TempDir(), "helper.sock"),
		AllowUIDs:  []int{os.Getuid()},
		Registry:   r,
		Runner:     runner,
		Audit:      func(string) {},
	})
	if err != nil {
		t.Fatalf("Serve: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	return runner, NewClient(srv.SocketPath())
}

// journalStdout 渲染 journalctl json 行 stdout：输入按时间正序（最旧在
// 前），与真实工具输出同形（实机钉死：每行一个 JSON 对象，
// __REALTIME_TIMESTAMP 为 epoch 微秒字符串）。
func journalStdout(entries ...[2]string) string {
	var b strings.Builder
	for _, e := range entries {
		rec := map[string]any{"__REALTIME_TIMESTAMP": e[0], "MESSAGE": e[1], "_PID": "7"}
		line, _ := json.Marshal(rec)
		b.Write(line)
		b.WriteByte('\n')
	}
	return b.String()
}

// TestJournalReadRoundTrip:全链（真 Server+Client）——stdout 就是结果，
// 最新在前；捕获声明与精确 argv 钉死。
func TestJournalReadRoundTrip(t *testing.T) {
	runner, cl := journalServer(t, Invocation{
		ExitCode:   0,
		StdoutTail: journalStdout([2]string{"1791390154955275", "older line"}, [2]string{"1791390155383042", "newer line"}),
	}, nil)
	raw, err := cl.Call(context.Background(), ActionJournalRead, JournalPayload{
		Units: []string{"nasd.service"}, Lines: 3,
	})
	if err != nil {
		t.Fatalf("Call: %v", err)
	}
	var res JournalReadResult
	if err := json.Unmarshal(raw, &res); err != nil {
		t.Fatalf("result %s is not a JournalReadResult: %v", raw, err)
	}
	if len(res.Entries) != 2 {
		t.Fatalf("entries = %d, want 2", len(res.Entries))
	}
	// 渲染序：最新在前（journalctl 时间正序进，Parse 翻转）。
	if res.Entries[0].TS != "1791390155383042" || res.Entries[0].Message != "newer line" {
		t.Fatalf("first entry = %+v, want the newest line", res.Entries[0])
	}
	if res.Entries[1].TS != "1791390154955275" || res.Entries[1].Message != "older line" {
		t.Fatalf("second entry = %+v, want the older line", res.Entries[1])
	}
	if res.Partial {
		t.Fatal("a complete capture must not be marked partial")
	}
	plans := runner.recorded()
	if len(plans) != 1 {
		t.Fatalf("spawn plans = %d, want 1", len(plans))
	}
	if !plans[0].CaptureStdout {
		t.Fatal("the read spawn must declare CaptureStdout")
	}
	// 空输出（journalctl 空结果 = exit 0 + 空 stdout，实机钉死）。
	runner, cl = journalServer(t, Invocation{ExitCode: 0}, nil)
	raw, err = cl.Call(context.Background(), ActionJournalRead, JournalPayload{Units: []string{"nasd.service"}, Lines: 3})
	if err != nil {
		t.Fatalf("empty read: %v", err)
	}
	res = JournalReadResult{}
	if err := json.Unmarshal(raw, &res); err != nil {
		t.Fatalf("empty result %s: %v", raw, err)
	}
	if len(res.Entries) != 0 || res.Partial {
		t.Fatalf("empty result = %+v, want zero entries", res)
	}
}

// TestJournalReadFailureTerminal:journalctl 非零退出是观察到的读失败终
// 态（读无副作用——不是 UNCERTAIN）。
func TestJournalReadFailureTerminal(t *testing.T) {
	_, cl := journalServer(t, Invocation{
		ExitCode:   1,
		StderrTail: "No journal files were found.",
	}, nil)
	_, err := cl.Call(context.Background(), ActionJournalRead, JournalPayload{Units: []string{"nasd.service"}, Lines: 3})
	if !errs.Is(err, CodeInvocationFailed) {
		t.Fatalf("err = %v, want typed INVOCATION_FAILED", err)
	}
	if errs.Is(err, CodeInvocationUncertain) {
		t.Fatal("a failed read must not be reported uncertain (reads have no side effect)")
	}
}

// TestJournalReadUncertain:不可收割照旧 UNCERTAIN。
func TestJournalReadUncertain(t *testing.T) {
	_, cl := journalServer(t, Invocation{Uncertain: true, UncertainReason: "reap lost"}, nil)
	_, err := cl.Call(context.Background(), ActionJournalRead, JournalPayload{Units: []string{"nasd.service"}, Lines: 3})
	if !errs.Is(err, CodeInvocationUncertain) {
		t.Fatalf("err = %v, want typed INVOCATION_UNCERTAIN", err)
	}
}

// TestJournalReadDecodeInvalid:exit 0 但 stdout 不是承诺形状 = 读失败
// （typed，reason token 机器可查——不化妆不猜）。
func TestJournalReadDecodeInvalid(t *testing.T) {
	_, cl := journalServer(t, Invocation{ExitCode: 0, StdoutTail: "-- Logs begin at Sat 2026-09-26 16:01:35 CST. --\n"}, nil)
	_, err := cl.Call(context.Background(), ActionJournalRead, JournalPayload{Units: []string{"nasd.service"}, Lines: 3})
	if !errs.Is(err, CodeInvocationFailed) {
		t.Fatalf("err = %v, want typed INVOCATION_FAILED", err)
	}
	var e *errs.Error
	if !errors.As(err, &e) || e.Details["reason"] != ReasonReadDecodeInvalid {
		t.Fatalf("reason token = %v, want %s", e, ReasonReadDecodeInvalid)
	}
}

// TestJournalParsePartialMark:截断前缀声明 partial 并丢弃头部被切断的
// 残行——截断是要声明的预算事实。
func TestJournalParsePartialMark(t *testing.T) {
	truncated := StdoutTruncatedMark + `{"__REALTIME_TIMESTAMP":"17913","MESS`
	stdout := truncated + "\n" + journalStdout([2]string{"1791390155383042", "kept line"})
	out, err := ParseJournalRead(stdout)
	if err != nil {
		t.Fatalf("ParseJournalRead: %v", err)
	}
	res := out.(JournalReadResult)
	if !res.Partial {
		t.Fatal("a truncated capture must be marked partial")
	}
	if len(res.Entries) != 1 || res.Entries[0].Message != "kept line" {
		t.Fatalf("entries = %+v, want only the intact line", res.Entries)
	}
	// 无标记 + 无尾随换行的完整单行也解析（稳健性）。
	out, err = ParseJournalRead(`{"__REALTIME_TIMESTAMP":"1","MESSAGE":"x"}`)
	if err != nil {
		t.Fatalf("ParseJournalRead(single line): %v", err)
	}
	if res = out.(JournalReadResult); res.Partial || len(res.Entries) != 1 {
		t.Fatalf("single line result = %+v", res)
	}
}

// TestJournalParseMessageProjections:MESSAGE 三态——字符串原样、字节数
// 组显式 base64 编码、缺席空串（绝不化妆）。
func TestJournalParseMessageProjections(t *testing.T) {
	rawBytes := []byte{0xff, 0xfe, 0x01}
	out, err := ParseJournalRead(`{"__REALTIME_TIMESTAMP":"5","MESSAGE":[255,254,1]}` + "\n" +
		`{"__REALTIME_TIMESTAMP":"6"}` + "\n")
	if err != nil {
		t.Fatalf("ParseJournalRead: %v", err)
	}
	res := out.(JournalReadResult)
	if len(res.Entries) != 2 {
		t.Fatalf("entries = %d, want 2", len(res.Entries))
	}
	want := "base64:" + base64.StdEncoding.EncodeToString(rawBytes)
	if res.Entries[1].Message != want {
		t.Fatalf("byte-array message = %q, want %q", res.Entries[1].Message, want)
	}
	if res.Entries[0].Message != "" {
		t.Fatalf("absent message = %q, want empty (absence is not fabricated)", res.Entries[0].Message)
	}
	// MESSAGE 是非字符串非数组（数字）：承诺形状拒绝。
	if _, err := ParseJournalRead(`{"__REALTIME_TIMESTAMP":"5","MESSAGE":42}`); err == nil {
		t.Fatal("a numeric MESSAGE must be a decode refusal")
	}
}
