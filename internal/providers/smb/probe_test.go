package smb

// L4 协议探测的裁决单元钉测(probe.go Negotiate/judgeNegotiate):每条线
// 上判据都用真 TCP 监听者钉(回显/哑/http 帧告示/截断),真实协议正例由
// probevertical_test.go 在真 smbd 上钉。三态纪律:确证负 NotServed、证据
// 没赚到 Unknown,两者绝不互折。

import (
	"context"
	"io"
	"net"
	"strings"
	"testing"
	"time"
)

// startListener spawns a real TCP listener serving one scripted connection
// handler; returns its port and a stop func.
func startListener(t *testing.T, handle func(c net.Conn)) (int, func()) {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				handle(c)
			}(conn)
		}
	}()
	return l.Addr().(*net.TCPAddr).Port, func() { l.Close(); <-done }
}

func probePort(t *testing.T, port int) ProtocolResult {
	t.Helper()
	res, err := Negotiate(context.Background(), "127.0.0.1", port)
	if err != nil {
		t.Fatalf("negotiate probe returned a typed error (want outcome only): %v", err)
	}
	return res
}

// 请求形状:探测请求必须是一帧真实 SMB2 NEGOTIATE(NBSS 前导 + feSMB 头
// + 协商体)。回显监听者把请求原样送回,本测试据此逐字节核对请求形状。
func TestNegotiateRequestShape(t *testing.T) {
	// 请求字节由 handler goroutine 采集,经 channel 交接到主测试 goroutine:
	// probePort 返回不构成 happens-before,无同步的跨 goroutine 读写是
	// data race,主测试也可能读到部分写入的帧(naslo-hqey)。
	gotCh := make(chan []byte, 1)
	port, stop := startListener(t, func(c net.Conn) {
		buf := make([]byte, 4096)
		n, _ := c.Read(buf)
		gotCh <- buf[:n]
	})
	defer stop()
	_ = probePort(t, port)
	got := <-gotCh
	if len(got) < 4+64+36 {
		t.Fatalf("the probe request is too short for NBSS+SMB2 header+negotiate body: %d bytes", len(got))
	}
	if got[0] != 0x00 {
		t.Fatalf("request must open with the NBSS session type byte 0x00, got %#x", got[0])
	}
	n := int(got[1])<<16 | int(got[2])<<8 | int(got[3])
	if n != 256 {
		t.Fatalf("NBSS length must cover the 256-byte negotiate frame, got %d", n)
	}
	frame := got[4:]
	if string(frame[0:4]) != "\xfeSMB" {
		t.Fatalf("request frame must carry the SMB2 protocol signature, got %q", frame[0:4])
	}
	// 协商请求自身的方向位必须是 0(redirector-to-server):应答裁决的
	// server-to-redirect 判据才有区分力(回显探测因此可辨)。
	flags := uint32(frame[16]) | uint32(frame[17])<<8 | uint32(frame[18])<<16 | uint32(frame[19])<<24
	if flags&0x00000001 != 0 {
		t.Fatalf("the request must not carry the server-to-redirect flag, flags=%#x", flags)
	}
	command := uint16(frame[12]) | uint16(frame[13])<<8
	if command != 0 {
		t.Fatalf("the request command must be NEGOTIATE (0), got %d", command)
	}
	mid := uint64(frame[24]) | uint64(frame[25])<<8 | uint64(frame[26])<<16 | uint64(frame[27])<<24 |
		uint64(frame[28])<<32 | uint64(frame[29])<<40 | uint64(frame[30])<<48 | uint64(frame[31])<<56
	if mid != 0 {
		t.Fatalf("the negotiate MessageId must be 0 (Samba 4.25 silently ignores non-zero), got %d", mid)
	}
}

func TestNegotiateClosedPortIsNotServed(t *testing.T) {
	res := probePort(t, closedPort(t))
	if res.Outcome != ProtocolNotServed {
		t.Fatalf("outcome = %q (%s), want NotServed on a genuinely closed port", res.Outcome, res.Detail)
	}
	if !strings.Contains(res.Detail, "refused") {
		t.Fatalf("the negative must name its cause (refusal), got %q", res.Detail)
	}
}

func TestNegotiateEchoListenerIsNotServed(t *testing.T) {
	port, stop := startListener(t, func(c net.Conn) {
		_, _ = io.Copy(c, c)
	})
	defer stop()
	res := probePort(t, port)
	if res.Outcome != ProtocolNotServed {
		t.Fatalf("outcome = %q (%s), want NotServed: an echo is not an SMB server", res.Outcome, res.Detail)
	}
	if !strings.Contains(res.Detail, "server-to-redirect") {
		t.Fatalf("the echo must be identified by its missing direction flag, got %q", res.Detail)
	}
}

func TestNegotiateForeignBannerIsNotServed(t *testing.T) {
	port, stop := startListener(t, func(c net.Conn) {
		_, _ = c.Write([]byte("HTTP/1.1 400 Bad Request\r\n\r\n"))
	})
	defer stop()
	res := probePort(t, port)
	if res.Outcome != ProtocolNotServed {
		t.Fatalf("outcome = %q (%s), want NotServed: a non-SMB banner is positive negative evidence", res.Outcome, res.Detail)
	}
	if !strings.Contains(res.Detail, "not a NetBIOS session message") {
		t.Fatalf("the banner must be identified at the NBSS layer, got %q", res.Detail)
	}
}

func TestNegotiateSilenceIsUnknown(t *testing.T) {
	port, stop := startListener(t, func(c net.Conn) {
		_, _ = io.Copy(io.Discard, c) // accept, read, never answer
		time.Sleep(2 * negotiateTimeout)
	})
	defer stop()
	res := probePort(t, port)
	if res.Outcome != ProtocolUnknown {
		t.Fatalf("outcome = %q (%s), want Unknown: silence is evidence not earned, never a negative", res.Outcome, res.Detail)
	}
}

func TestNegotiateCloseWithoutAnswerIsUnknown(t *testing.T) {
	port, stop := startListener(t, func(c net.Conn) {
		_, _ = io.Copy(io.Discard, c) // read the request, close with no answer
	})
	defer stop()
	res := probePort(t, port)
	if res.Outcome != ProtocolUnknown {
		t.Fatalf("outcome = %q (%s), want Unknown: a silent close proves nothing", res.Outcome, res.Detail)
	}
}

func TestNegotiateNonSMBFrameIsNotServed(t *testing.T) {
	port, stop := startListener(t, func(c net.Conn) {
		_, _ = c.Write([]byte{0x00, 0x00, 0x00, 0x0f})
		_, _ = c.Write([]byte("NOT SMB AT ALL!"))
	})
	defer stop()
	res := probePort(t, port)
	if res.Outcome != ProtocolNotServed {
		t.Fatalf("outcome = %q (%s), want NotServed: a NBSS-shaped frame of non-SMB bytes is positive negative evidence", res.Outcome, res.Detail)
	}
}

func TestNegotiateSMB1OnlyIsNotServed(t *testing.T) {
	// SMB1 应答帧:\xffSMB 签名 + 32B SMB1 头 + 协商应答体(形状足可
	// 触发协议代判定即可)。
	body := make([]byte, 40)
	body[0], body[1], body[2], body[3] = 0xff, 'S', 'M', 'B'
	body[4] = 0x12 // SMB_COM_NEGOTIATE
	port, stop := startListener(t, func(c net.Conn) {
		_, _ = c.Write([]byte{0x00, 0x00, 0x00, byte(len(body))})
		_, _ = c.Write(body)
	})
	defer stop()
	res := probePort(t, port)
	if res.Outcome != ProtocolNotServed {
		t.Fatalf("outcome = %q (%s), want NotServed: an SMB1-only negotiant cannot serve the pinned SMB2+ baseline", res.Outcome, res.Detail)
	}
	if !strings.Contains(res.Detail, "SMB1") {
		t.Fatalf("the SMB1 arm must be named, got %q", res.Detail)
	}
}

func TestNegotiateTruncatedAnswerIsUnknown(t *testing.T) {
	port, stop := startListener(t, func(c net.Conn) {
		// NBSS 宣称一整帧,只送半个头就收线:证据截断,不是判负。
		_, _ = c.Write([]byte{0x00, 0x00, 0x00, 0x40})
		_, _ = c.Write([]byte("\xfeSMB\x40\x00"))
	})
	defer stop()
	res := probePort(t, port)
	if res.Outcome != ProtocolUnknown {
		t.Fatalf("outcome = %q (%s), want Unknown: a truncated answer is evidence not earned", res.Outcome, res.Detail)
	}
}

// judgeNegotiate 的纯函数臂:应答结构/dialect/状态字的裁决边界。
func TestJudgeNegotiateBoundaries(t *testing.T) {
	resp := func(mutate func(f []byte)) []byte {
		f := make([]byte, smb2HeaderSize+32)
		copy(f, "\xfeSMB")
		f[4], f[5] = 64, 0        // header structure size
		f[64], f[65] = 65, 0      // negotiate response structure
		f[68], f[69] = 0x02, 0x03 // dialect 0x0302
		f[16] = 0x01              // server-to-redirect
		if mutate != nil {
			mutate(f)
		}
		return f
	}
	if got := judgeNegotiate("t", resp(nil)); got.Outcome != ProtocolServed {
		t.Fatalf("a well-formed 3.0.2 response must be Served, got %q (%s)", got.Outcome, got.Detail)
	}
	if got := judgeNegotiate("t", resp(func(f []byte) { f[16] = 0 })); got.Outcome != ProtocolNotServed {
		t.Fatalf("missing direction flag must be NotServed, got %q", got.Outcome)
	}
	if got := judgeNegotiate("t", resp(func(f []byte) { f[8] = 0x22 })); got.Outcome != ProtocolNotServed {
		t.Fatalf("error NT status must be NotServed, got %q", got.Outcome)
	}
	if got := judgeNegotiate("t", resp(func(f []byte) { f[68], f[69] = 0xff, 0xff })); got.Outcome != ProtocolServed {
		t.Fatalf("a 0xffff (wildcard) dialect word must still be judged on the wire shape alone, got %q (%s)", got.Outcome, got.Detail)
	}
	// dialect < 0x0202:低于 SMB2 基线,确证负。
	if got := judgeNegotiate("t", resp(func(f []byte) { f[68], f[69] = 0x00, 0x02 })); got.Outcome != ProtocolNotServed {
		t.Fatalf("a sub-2.0.2 dialect must be NotServed, got %q", got.Outcome)
	}
	// 应答结构 36(回显请求的形状)→ NotServed。
	if got := judgeNegotiate("t", resp(func(f []byte) { f[64], f[65] = 36, 0 })); got.Outcome != ProtocolNotServed {
		t.Fatalf("a structure-36 body is our own request echoed, got %q", got.Outcome)
	}
	// 签名非 SMB → NotServed;过短 → Unknown。
	if got := judgeNegotiate("t", []byte("JUNKJUNKJUNKJUNKJUNKJUNKJUNKJUNKJUNKJUNKJUNKJUNKJUNKJUNKJUNKJUNK")); got.Outcome != ProtocolNotServed {
		t.Fatalf("non-SMB bytes must be NotServed, got %q", got.Outcome)
	}
	if got := judgeNegotiate("t", []byte("\xfeSMBshort")); got.Outcome != ProtocolUnknown {
		t.Fatalf("an over-short frame is evidence not earned, got %q", got.Outcome)
	}
}
