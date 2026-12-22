package system

// NUT 观察面钉测试(naslo-uty.1 验收:模拟 NUT 服务器驱动真客户端):
//   - 测试内起 TCP 假 upsd,按协议逐字段应答(LIST UPS 框架行、GET VAR
//     VAR 行、ERR 应答),真 Client 走完整 dial→协议→分类链路;
//   - OB / LB(市电)/ FSD / stale(ERR DATA-STALE)四类场景各一,全部
//     由模拟服务器驱动,不 mock 客户端;
//   - fail-closed 负例:连接拒绝、协议偏差、UPS 缺席/多义/名字失踪、
//     未知 token、空 status——一律 typed Unknown,绝不猜 Online;
//   - 只读协议面:线上只允许 LIST UPS / GET VAR;
//   - 单协议线 8 KiB 上界(NX-0506④)。

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeNUT 是最小的脚本化 upsd:按脚本应答 LIST UPS 与 GET VAR,并记录
// 收到的协议行(供只读面断言)。
type fakeNUT struct {
	ln       net.Listener
	upsList  string // BEGIN/END 之间的 UPS 行("" = 无)
	statusFn func(ups string) string
	errOnGet bool // GET VAR 回答 ERR DATA-STALE(stale 腿)
	mu       sync.Mutex
	got      []string
}

func newFakeNUT(t *testing.T, upsList string, statusFn func(ups string) string) *fakeNUT {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	f := &fakeNUT{ln: ln, upsList: upsList, statusFn: statusFn}
	go f.serve()
	t.Cleanup(func() { _ = ln.Close() })
	return f
}

func (f *fakeNUT) addr() string { return f.ln.Addr().String() }

func (f *fakeNUT) record(line string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.got = append(f.got, line)
}

func (f *fakeNUT) served() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]string, len(f.got))
	copy(out, f.got)
	return out
}

func (f *fakeNUT) serve() {
	for {
		conn, err := f.ln.Accept()
		if err != nil {
			return
		}
		go f.handle(conn)
	}
}

func (f *fakeNUT) handle(conn net.Conn) {
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	r := bufio.NewReader(conn)
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		f.record(strings.TrimRight(line, "\r\n"))
		switch {
		case strings.TrimSpace(line) == "LIST UPS":
			fmt.Fprintf(conn, "BEGIN LIST UPS\n%sEND LIST UPS\n", f.upsList)
		case strings.HasPrefix(line, "GET VAR "):
			if f.errOnGet {
				// NUT 的服务器侧 stale 形态:数据过期,UPS 上报不可信。
				fmt.Fprintf(conn, "ERR DATA-STALE\n")
				return
			}
			fields := strings.Fields(line)
			if len(fields) == 4 && fields[3] == "ups.status" {
				fmt.Fprintf(conn, "VAR %s ups.status %q\n", fields[2], f.statusFn(fields[2]))
			} else {
				fmt.Fprintf(conn, "ERR UNKNOWN-VAR\n")
			}
		default:
			fmt.Fprintf(conn, "ERR UNKNOWN-COMMAND\n")
		}
	}
}

func singleUPS(t *testing.T, status string) *fakeNUT {
	t.Helper()
	return newFakeNUT(t, "UPS lab-ups \"Lab UPS\"\n", func(string) string { return status })
}

// TestObserveClassifiesFixtureStatusForms:模拟服务器逐状态驱动真
// 客户端(OB/LB/FSD 场景各在表内,经完整 TCP 协议解析)。
func TestObserveClassifiesFixtureStatusForms(t *testing.T) {
	cases := []struct {
		name          string
		status        string
		wantCondition Condition
		wantOnBattery bool
	}{
		{"online", "OL", ConditionOnline, false},
		{"online with charging noise", "OL CHRG", ConditionOnline, false},
		{"on battery", "OB", ConditionOnBattery, true},
		{"on battery discharging", "OB DISCHRG", ConditionOnBattery, true},
		{"low battery on battery", "OB LB", ConditionLowBattery, true},
		{"low battery on mains", "OL LB", ConditionLowBattery, false},
		{"forced shutdown", "FSD", ConditionForcedShutdown, false},
		{"forced shutdown on battery", "OB FSD", ConditionForcedShutdown, true},
		{"forced shutdown token order independent", "FSD OB LB", ConditionForcedShutdown, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := singleUPS(t, tc.status)
			c := NewClient(f.addr(), "")
			obs := c.Observe(context.Background())
			if obs.Condition != tc.wantCondition {
				t.Fatalf("condition = %q, want %q (reason=%q)", obs.Condition, tc.wantCondition, obs.Reason)
			}
			if obs.OnBattery != tc.wantOnBattery {
				t.Fatalf("onBattery = %v, want %v", obs.OnBattery, tc.wantOnBattery)
			}
			if obs.UpsName != "lab-ups" {
				t.Fatalf("ups name = %q, want lab-ups (auto-discovered)", obs.UpsName)
			}
			if obs.RawStatus != tc.status {
				t.Fatalf("raw status = %q, want %q", obs.RawStatus, tc.status)
			}
			if obs.Reason != "" {
				t.Fatalf("known condition carried a reason: %q", obs.Reason)
			}
			if obs.ObservedAt.IsZero() {
				t.Fatalf("known observation missing ObservedAt")
			}
		})
	}
}

// TestObserveStaleServerReply:stale 场景经模拟服务器驱动——upsd 对
// GET VAR 回答 "ERR DATA-STALE"(协议原文),真客户端必须归类 typed
// Unknown 并携带服务器原因,绝不降级成 ONLINE。
func TestObserveStaleServerReplyIsTypedUnknown(t *testing.T) {
	f := newFakeNUT(t, "UPS lab-ups \"Lab UPS\"\n", func(string) string { return "OL" })
	f.errOnGet = true
	obs := NewClient(f.addr(), "").Observe(context.Background())
	if obs.Condition != ConditionUnknown {
		t.Fatalf("stale server reply observed as %q, want UNKNOWN", obs.Condition)
	}
	if !strings.Contains(obs.Reason, "ERR DATA-STALE") {
		t.Fatalf("reason %q should carry the server's stale ERR line", obs.Reason)
	}
	if !obs.ObservedAt.IsZero() {
		t.Fatalf("failed read must not carry an observation stamp")
	}
}

func TestObserveFailClosedNegatives(t *testing.T) {
	t.Run("connection refused is typed Unknown", func(t *testing.T) {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatalf("listen: %v", err)
		}
		addr := ln.Addr().String()
		_ = ln.Close() // 此后无人监听
		c := NewClient(addr, "")
		obs := c.Observe(context.Background())
		if obs.Condition != ConditionUnknown {
			t.Fatalf("dead server observed as %q, want UNKNOWN", obs.Condition)
		}
		if obs.Reason == "" {
			t.Fatalf("typed Unknown must carry its reason")
		}
	})

	t.Run("server reports no UPS is Unknown not ONLINE", func(t *testing.T) {
		f := newFakeNUT(t, "", func(string) string { return "OL" })
		obs := NewClient(f.addr(), "").Observe(context.Background())
		if obs.Condition != ConditionUnknown {
			t.Fatalf("no-UPS observation = %q, want UNKNOWN", obs.Condition)
		}
	})

	t.Run("ambiguous UPS set without explicit name is Unknown", func(t *testing.T) {
		f := newFakeNUT(t, "UPS a \"A\"\nUPS b \"B\"\n", func(string) string { return "OL" })
		obs := NewClient(f.addr(), "").Observe(context.Background())
		if obs.Condition != ConditionUnknown {
			t.Fatalf("ambiguous observation = %q, want UNKNOWN", obs.Condition)
		}
	})

	t.Run("configured UPS absent from the reported set is Unknown", func(t *testing.T) {
		f := newFakeNUT(t, "UPS other \"Other\"\n", func(string) string { return "OL" })
		obs := NewClient(f.addr(), "lab-ups").Observe(context.Background())
		if obs.Condition != ConditionUnknown {
			t.Fatalf("absent named UPS = %q, want UNKNOWN", obs.Condition)
		}
	})

	t.Run("explicit named UPS is observed", func(t *testing.T) {
		f := newFakeNUT(t, "UPS a \"A\"\nUPS b \"B\"\n", func(string) string { return "OB" })
		obs := NewClient(f.addr(), "b").Observe(context.Background())
		if obs.Condition != ConditionOnBattery || obs.UpsName != "b" {
			t.Fatalf("named observation = %q/%q, want ON_BATTERY/b", obs.Condition, obs.UpsName)
		}
	})

	t.Run("protocol deviation is Unknown", func(t *testing.T) {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatalf("listen: %v", err)
		}
		t.Cleanup(func() { _ = ln.Close() })
		conns := make(chan net.Conn, 1)
		go func() {
			for {
				conn, err := ln.Accept()
				if err != nil {
					return
				}
				// 不是 NUT 服务器:HTTP 形状的乱入应答。
				fmt.Fprintf(conn, "HTTP/1.1 400 Bad Request\r\n\r\n")
				conns <- conn
			}
		}()
		obs := NewClient(ln.Addr().String(), "").Observe(context.Background())
		if obs.Condition != ConditionUnknown {
			t.Fatalf("garbage reply observed as %q, want UNKNOWN", obs.Condition)
		}
		select {
		case conn := <-conns:
			_ = conn.Close()
		default:
		}
	})

	t.Run("unrecognized tokens are Unknown not guessed healthy", func(t *testing.T) {
		condition, _, reason := ClassifyStatus("OFF")
		if condition != ConditionUnknown || reason == "" {
			t.Fatalf("OFF classified %q (reason=%q), want UNKNOWN", condition, reason)
		}
		condition, _, _ = ClassifyStatus("BYPASS")
		if condition != ConditionUnknown {
			t.Fatalf("BYPASS classified %q, want UNKNOWN", condition)
		}
	})

	t.Run("empty status is Unknown", func(t *testing.T) {
		condition, _, reason := ClassifyStatus("")
		if condition != ConditionUnknown || reason == "" {
			t.Fatalf("empty classified %q (reason=%q), want UNKNOWN", condition, reason)
		}
	})

	t.Run("hung server is bounded by the observe budget", func(t *testing.T) {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatalf("listen: %v", err)
		}
		t.Cleanup(func() { _ = ln.Close() })
		done := make(chan struct{})
		go func() {
			conn, err := ln.Accept()
			if err != nil {
				close(done)
				return
			}
			// Accept 后永不回答:客户端自带预算收口整个交换。
			buf := make([]byte, 1)
			for {
				if _, err := conn.Read(buf); err != nil {
					break
				}
			}
			_ = conn.Close()
			close(done)
		}()
		start := time.Now()
		obs := NewClient(ln.Addr().String(), "").Observe(context.Background())
		if obs.Condition != ConditionUnknown {
			t.Fatalf("hung server = %q, want UNKNOWN", obs.Condition)
		}
		if elapsed := time.Since(start); elapsed > 10*time.Second {
			t.Fatalf("observe took %s; the budget must bound latency", elapsed)
		}
		<-done
	})
}

// 线上协议面钉:包内只允许 LIST UPS / GET VAR 两种形态——INSTCommands
// 写面(NUT SHUTDOWNCMD 等)与认证面在本包构造上不可达(§10:UPS 后端
// 是可信状态源,不是执行入口)。
func TestProtocolSurfaceIsReadOnly(t *testing.T) {
	f := singleUPS(t, "OL")
	_ = NewClient(f.addr(), "").Observe(context.Background())
	lines := f.served()
	if len(lines) == 0 {
		t.Fatalf("fake recorded no protocol lines: the observation did not reach the server")
	}
	for _, line := range lines {
		if line == "LIST UPS" || strings.HasPrefix(line, "GET VAR ") {
			continue
		}
		t.Fatalf("protocol surface emitted %q: only LIST UPS / GET VAR are allowed", line)
	}
}

// 单协议线 8 KiB 上界(NX-0506④):正常线照常读,恰达预算的线通过,
// 超预算的单窗线与无换行的流式线都被拒绝——对端用无限长线撑爆读
// 缓冲在构造上不可能。
func TestReadLineBoundedAt8KiB(t *testing.T) {
	ctx := context.Background()

	line, err := readLine(ctx, bufio.NewReader(strings.NewReader("BEGIN LIST UPS\n")))
	if err != nil || line != "BEGIN LIST UPS" {
		t.Fatalf("plain line = %q err=%v", line, err)
	}

	exact := strings.Repeat("a", maxLineBytes-1) + "\n"
	line, err = readLine(ctx, bufio.NewReader(strings.NewReader(exact)))
	if err != nil || len(line) != maxLineBytes-1 {
		t.Fatalf("exact-budget line len=%d err=%v, want accepted at %d-1", len(line), err, maxLineBytes)
	}

	over := strings.Repeat("a", maxLineBytes+1) + "\n"
	_, err = readLine(ctx, bufio.NewReaderSize(strings.NewReader(over), 32*1024))
	if err == nil || !strings.Contains(err.Error(), "8192") {
		t.Fatalf("over-budget single-window line err=%v, want the 8192-byte refusal", err)
	}

	endless := strings.Repeat("b", maxLineBytes*4)
	_, err = readLine(ctx, bufio.NewReaderSize(strings.NewReader(endless), 4096))
	if err == nil || !strings.Contains(err.Error(), "exceeds") {
		t.Fatalf("endless line err=%v, want the budget refusal", err)
	}
}
