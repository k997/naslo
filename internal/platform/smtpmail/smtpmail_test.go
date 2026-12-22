package smtpmail

// 测试纪律(docs/lessons/testing.md):不真连外网;本地 fake SMTP 服务器
// (net.Listen 临时端口,go test 内起)收信断言;STARTTLS 裁决的正负例、
// TLS 下限的行为级钉死(服务器只肯 TLS 1.1 → 握手必须失败,不是只设
// 字段)、凭据零泄漏、一次 Send = 恰好一次连接(渠道不内置重试的钉测)。

import (
	"bufio"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"fmt"
	"math/big"
	"mime"
	"net"
	"strings"
	"sync"
	"testing"
	"time"
)

// capturedMessage 是 fake 服务器收到的一条完整投递。
type capturedMessage struct {
	mailFrom string
	rcptTo   string
	data     string // DATA 载荷,点解除填充后按行以 \r\n 连接
}

// fakeSMTP 是最小但真实对话的 SMTP 服务器:220 问候、EHLO 能力行、
// STARTTLS(TLS 升级)、AUTH、MAIL/RCPT/DATA(点填充解除)、QUIT。
// 行为开关逐字段注入,负例由开关驱动,不是由解析器猜测。
type fakeSMTP struct {
	advertiseStartTLS bool
	advertiseAuth     bool
	requireAuth       bool
	rejectAuthCode    int    // 非 0:AUTH 一律以该码拒绝
	closeOnConnect    bool   // 受理后立即断开(模拟坏中继)
	serverTLSMax      uint16 // 服务器侧 TLS 上限(默认 0 = TLS 1.3)

	tlsConfig *tls.Config

	mu       sync.Mutex
	listener net.Listener
	conns    int // 受理的连接数(单次尝试钉测的证据)
	tlsConns int // 完成 TLS 升级的连接数
	authed   int // AUTH 被接受的次数
	messages []capturedMessage
	inFlight capturedMessage
}

func (s *fakeSMTP) start(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Skipf("no bindable port: %v", err)
	}
	s.listener = l
	go s.serve()
	t.Cleanup(func() { _ = l.Close() })
	return l.Addr().String()
}

func (s *fakeSMTP) serve() {
	for {
		conn, err := s.listener.Accept()
		if err != nil {
			return
		}
		go s.handle(conn)
	}
}

func (s *fakeSMTP) handle(conn net.Conn) {
	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
	s.mu.Lock()
	s.conns++
	closeIt := s.closeOnConnect
	s.mu.Unlock()
	if closeIt {
		_ = conn.Close()
		return
	}
	defer conn.Close()
	reader := bufio.NewReader(conn)
	write := func(line string) {
		_, _ = conn.Write([]byte(line + "\r\n"))
	}
	write("220 fake ready")

	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimRight(line, "\r\n")
		verb := strings.ToUpper(line)
		switch {
		case strings.HasPrefix(verb, "EHLO"):
			s.mu.Lock()
			feats := "250-fake"
			if s.advertiseStartTLS {
				feats += "\r\n250-STARTTLS"
			}
			if s.advertiseAuth {
				feats += "\r\n250-AUTH PLAIN"
			}
			feats += "\r\n250 8BITMIME"
			s.mu.Unlock()
			write(feats)
		case strings.HasPrefix(verb, "HELO"):
			write("250 fake")
		case strings.HasPrefix(verb, "STARTTLS"):
			s.mu.Lock()
			offered := s.advertiseStartTLS
			cfg := s.tlsConfig
			s.mu.Unlock()
			if !offered {
				write("502 5.5.2 STARTTLS not offered")
				continue
			}
			write("220 2.0.0 ready to start TLS")
			tlsConn := tls.Server(conn, cfg)
			if err := tlsConn.Handshake(); err != nil {
				return // 升级失败:连接作废,如实
			}
			s.mu.Lock()
			s.tlsConns++
			s.mu.Unlock()
			_ = tlsConn.SetDeadline(time.Now().Add(10 * time.Second))
			conn = tlsConn
			reader = bufio.NewReader(conn)
			write = func(l string) { _, _ = tlsConn.Write([]byte(l + "\r\n")) }
		case strings.HasPrefix(verb, "AUTH"):
			s.mu.Lock()
			reject := s.rejectAuthCode
			s.mu.Unlock()
			if reject != 0 {
				write(fmt.Sprintf("%d 5.7.8 authentication credentials invalid", reject))
				continue
			}
			s.mu.Lock()
			s.authed++
			s.mu.Unlock()
			write("235 2.7.0 accepted")
		case strings.HasPrefix(verb, "MAIL FROM:"):
			s.mu.Lock()
			needAuth := s.requireAuth && s.authed == 0
			s.mu.Unlock()
			if needAuth {
				write("530 5.7.0 authentication required")
				continue
			}
			s.mu.Lock()
			s.inFlight = capturedMessage{mailFrom: trimAngle(line[len("MAIL FROM:"):])}
			s.mu.Unlock()
			write("250 2.1.0 ok")
		case strings.HasPrefix(verb, "RCPT TO:"):
			s.mu.Lock()
			s.inFlight.rcptTo = trimAngle(line[len("RCPT TO:"):])
			s.mu.Unlock()
			write("250 2.1.5 ok")
		case verb == "DATA":
			write("354 end with <CR><LF>.<CR><LF>")
			var lines []string
			for {
				dl, err := reader.ReadString('\n')
				if err != nil {
					return
				}
				dl = strings.TrimRight(dl, "\r\n")
				if dl == "." {
					break
				}
				// 点解除填充:服务器视角的 ".." → "."。
				if strings.HasPrefix(dl, "..") {
					dl = dl[1:]
				}
				lines = append(lines, dl)
			}
			s.mu.Lock()
			s.inFlight.data = strings.Join(lines, "\r\n")
			s.messages = append(s.messages, s.inFlight)
			s.inFlight = capturedMessage{}
			s.mu.Unlock()
			write("250 2.0.0 accepted")
		case verb == "QUIT":
			write("221 2.0.0 bye")
			return
		default:
			write("500 5.5.2 unknown command")
		}
	}
}

func (s *fakeSMTP) count() (conns, tlsConns int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.conns, s.tlsConns
}

func (s *fakeSMTP) got() []capturedMessage {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]capturedMessage(nil), s.messages...)
}

func trimAngle(addr string) string {
	// net/smtp 在地址后追加 ESMTP 参数(如 " BODY=8BITMIME"):取 "<...>"
	// 内部,再剥参数。
	if gt := strings.IndexByte(addr, '>'); gt >= 0 {
		addr = addr[:gt]
	}
	addr = strings.TrimSpace(addr)
	addr = strings.TrimPrefix(addr, "<")
	return strings.TrimSuffix(addr, ">")
}

// selfCert 铸一枚测试自签证书(fake 服务器的 TLS 面)。
func selfCert(t *testing.T, dnsNames ...string) tls.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	tmpl := x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "127.0.0.1"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		IsCA:                  true,
		BasicConstraintsValid: true,
		IPAddresses:           []net.IP{net.ParseIP("127.0.0.1")},
		DNSNames:              dnsNames,
	}
	der, err := x509.CreateCertificate(rand.Reader, &tmpl, &tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatalf("create cert: %v", err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}

// newSender 构造指向 fake 服务器的 Sender。TLSConfig 注入跳过自签校验
// (loopback 测试特例;MinVersion 留零由包强制到 1.2)。
func newSender(t *testing.T, host string, port int, policy TLSPolicy, mutate func(*Config)) *Sender {
	t.Helper()
	cfg := Config{
		Host:      host,
		Port:      port,
		From:      "naslo@test.local",
		TLSPolicy: policy,
		TLSConfig: &tls.Config{InsecureSkipVerify: true}, //nolint:gosec // loopback 测试
		Now:       func() time.Time { return time.Date(2026, 10, 5, 8, 0, 0, 0, time.UTC) },
	}
	if mutate != nil {
		mutate(&cfg)
	}
	s, err := New(cfg)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return s
}

func TestSendDeliversMessage(t *testing.T) {
	srv := &fakeSMTP{}
	host, port := splitAddr(t, srv.start(t))
	s := newSender(t, host, port, PolicyAllowPlaintext, nil)

	msg := Message{
		To:             "ops@test.local",
		Subject:        "disk degraded",
		Body:           "SMART reports reallocated sectors\ntake .care before Friday",
		IdempotencyKey: "src/1/nr-1",
	}
	if err := s.Send(context.Background(), msg); err != nil {
		t.Fatalf("Send: %v", err)
	}
	got := srv.got()
	if len(got) != 1 {
		t.Fatalf("delivered %d messages, want 1", len(got))
	}
	m := got[0]
	if m.mailFrom != "naslo@test.local" || m.rcptTo != "ops@test.local" {
		t.Fatalf("envelope = %q -> %q", m.mailFrom, m.rcptTo)
	}
	for _, want := range []string{
		"From: naslo@test.local",
		"To: ops@test.local",
		"Subject: disk degraded",
		"Date: Mon, 05 Oct 2026 08:00:00 +0000",
		"X-Naslo-Idempotency-Key: src/1/nr-1",
		"MIME-Version: 1.0",
		`Content-Type: text/plain; charset="utf-8"`,
	} {
		if !strings.Contains(m.data, want+"\r\n") {
			t.Errorf("data missing %q:\n%s", want, m.data)
		}
	}
	if !strings.Contains(m.data, "Message-ID: <") {
		t.Errorf("data missing Message-ID header:\n%s", m.data)
	}
	// 正文 CRLF 规范化 + 点填充解除后逐字到达(行首 "." 由客户端填充、
	// 服务器解除,round-trip 恢复原行)。
	if !strings.Contains(m.data, "SMART reports reallocated sectors\r\ntake .care before Friday") {
		t.Errorf("body lines wrong:\n%s", m.data)
	}
	if _, after, found := strings.Cut(m.data, "\r\n\r\n"); !found || !strings.HasPrefix(after, "SMART") {
		t.Errorf("body does not start after the header blank line:\n%s", m.data)
	}
}

func TestMessageIDStablePerIdempotencyKey(t *testing.T) {
	srv := &fakeSMTP{}
	host, port := splitAddr(t, srv.start(t))
	s := newSender(t, host, port, PolicyAllowPlaintext, nil)

	ctx := context.Background()
	m := Message{To: "ops@test.local", Subject: "s", Body: "b", IdempotencyKey: "k/1"}
	if err := s.Send(ctx, m); err != nil {
		t.Fatalf("send 1: %v", err)
	}
	if err := s.Send(ctx, m); err != nil { // at-least-once 重发,同键
		t.Fatalf("send 2: %v", err)
	}
	m2 := m
	m2.IdempotencyKey = "k/2"
	if err := s.Send(ctx, m2); err != nil {
		t.Fatalf("send 3: %v", err)
	}
	got := srv.got()
	if len(got) != 3 {
		t.Fatalf("delivered %d, want 3", len(got))
	}
	id := func(i int) string {
		for _, l := range strings.Split(got[i].data, "\r\n") {
			if strings.HasPrefix(l, "Message-ID: ") {
				return l
			}
		}
		t.Fatalf("no Message-ID in message %d:\n%s", i, got[i].data)
		return ""
	}
	if id(0) != id(1) {
		t.Errorf("same idempotency key produced different Message-IDs:\n%s\n%s", id(0), id(1))
	}
	if id(0) == id(2) {
		t.Errorf("different keys share a Message-ID: %s", id(0))
	}
}

// TestRequireStartTLSRefusesPlaintextServer 是安全缺省的负例:服务器不
// 宣告 STARTTLS 时,缺省策略 typed 拒绝并携带原因(主机与策略逐字在
// 场),不静默明文发送——服务器一条消息都没收到。
func TestRequireStartTLSRefusesPlaintextServer(t *testing.T) {
	srv := &fakeSMTP{}
	host, port := splitAddr(t, srv.start(t))
	s := newSender(t, host, port, PolicyRequireStartTLS, nil)

	err := s.Send(context.Background(), Message{To: "ops@test.local", Subject: "s", Body: "b", IdempotencyKey: "k"})
	if err == nil {
		t.Fatal("Send must refuse a plaintext-only server under require-starttls")
	}
	if !strings.Contains(err.Error(), "does not advertise STARTTLS") ||
		!strings.Contains(err.Error(), host) ||
		!strings.Contains(err.Error(), "require-starttls") {
		t.Errorf("refusal must carry the verbatim reason, got: %v", err)
	}
	if got := srv.got(); len(got) != 0 {
		t.Errorf("server received %d messages under a policy refusal, want 0", len(got))
	}
	conns, _ := srv.count()
	if conns != 1 {
		t.Errorf("conns = %d, want 1 (exactly one attempt)", conns)
	}
}

func TestStartTLSUpgradesConnection(t *testing.T) {
	cert := selfCert(t)
	srv := &fakeSMTP{
		advertiseStartTLS: true,
		tlsConfig:         &tls.Config{Certificates: []tls.Certificate{cert}},
	}
	host, port := splitAddr(t, srv.start(t))
	s := newSender(t, host, port, PolicyRequireStartTLS, nil)

	if err := s.Send(context.Background(), Message{To: "ops@test.local", Subject: "s", Body: "b", IdempotencyKey: "k"}); err != nil {
		t.Fatalf("Send: %v", err)
	}
	_, tlsConns := srv.count()
	if tlsConns != 1 {
		t.Fatalf("tlsConns = %d, want 1 (the message travelled inside TLS)", tlsConns)
	}
	if got := srv.got(); len(got) != 1 || got[0].rcptTo != "ops@test.local" {
		t.Fatalf("delivered = %+v", got)
	}
}

// TestAllowPlaintextStillUpgradesWhenOffered 钉死放行策略的边界:它是
// 「不宣告就放行」,不是「拒绝加密」——宣告了 STARTTLS 仍照常升级。
func TestAllowPlaintextStillUpgradesWhenOffered(t *testing.T) {
	cert := selfCert(t)
	srv := &fakeSMTP{
		advertiseStartTLS: true,
		tlsConfig:         &tls.Config{Certificates: []tls.Certificate{cert}},
	}
	host, port := splitAddr(t, srv.start(t))
	s := newSender(t, host, port, PolicyAllowPlaintext, nil)

	if err := s.Send(context.Background(), Message{To: "ops@test.local", Subject: "s", Body: "b", IdempotencyKey: "k"}); err != nil {
		t.Fatalf("Send: %v", err)
	}
	if _, tlsConns := srv.count(); tlsConns != 1 {
		t.Fatalf("tlsConns = %d, want 1 (encryption used whenever offered)", tlsConns)
	}
}

// TestTLSFloorPinnedBehaviorally:服务器只肯 TLS 1.1 时,握手必须失败、
// 消息不得离站——TLS 下限是行为属性,不是配置字段(identity-security
// 「TLS 下限行为级钉死」)。
func TestTLSFloorPinnedBehaviorally(t *testing.T) {
	cert := selfCert(t)
	srv := &fakeSMTP{
		advertiseStartTLS: true,
		tlsConfig: &tls.Config{
			Certificates: []tls.Certificate{cert},
			MaxVersion:   tls.VersionTLS11, // 只提供下限以下的版本
		},
	}
	host, port := splitAddr(t, srv.start(t))
	s := newSender(t, host, port, PolicyRequireStartTLS, nil)

	err := s.Send(context.Background(), Message{To: "ops@test.local", Subject: "s", Body: "b", IdempotencyKey: "k"})
	if err == nil {
		t.Fatal("Send must fail when the server cannot meet the TLS 1.2 floor")
	}
	if !strings.Contains(err.Error(), "STARTTLS") {
		t.Errorf("error should name the failing stage, got: %v", err)
	}
	if got := srv.got(); len(got) != 0 {
		t.Errorf("server received %d messages despite the failed upgrade, want 0", len(got))
	}
}

func TestAuthOverTLS(t *testing.T) {
	cert := selfCert(t)
	srv := &fakeSMTP{
		advertiseStartTLS: true,
		advertiseAuth:     true,
		requireAuth:       true,
		tlsConfig:         &tls.Config{Certificates: []tls.Certificate{cert}},
	}
	host, port := splitAddr(t, srv.start(t))
	s := newSender(t, host, port, PolicyRequireStartTLS, func(c *Config) {
		c.Username, c.Password = "naslo", "s3cret-hunter2"
	})

	if err := s.Send(context.Background(), Message{To: "ops@test.local", Subject: "s", Body: "b", IdempotencyKey: "k"}); err != nil {
		t.Fatalf("Send: %v", err)
	}
	srv.mu.Lock()
	authed := srv.authed
	srv.mu.Unlock()
	if authed != 1 {
		t.Fatalf("authed = %d, want 1", authed)
	}
	if got := srv.got(); len(got) != 1 {
		t.Fatalf("delivered %d, want 1", len(got))
	}
}

// TestAuthRejectedNeverLeaksPassword:服务器拒绝凭据时,错误如实上抛
// 但绝不携带密码文本(秘密不明文进错误消息)。
func TestAuthRejectedNeverLeaksPassword(t *testing.T) {
	const password = "hunter2-secret-value"
	cert := selfCert(t)
	srv := &fakeSMTP{
		advertiseStartTLS: true,
		advertiseAuth:     true,
		rejectAuthCode:    535,
		tlsConfig:         &tls.Config{Certificates: []tls.Certificate{cert}},
	}
	host, port := splitAddr(t, srv.start(t))
	s := newSender(t, host, port, PolicyRequireStartTLS, func(c *Config) {
		c.Username, c.Password = "naslo", password
	})

	err := s.Send(context.Background(), Message{To: "ops@test.local", Subject: "s", Body: "b", IdempotencyKey: "k"})
	if err == nil {
		t.Fatal("Send must fail when the relay rejects the credentials")
	}
	if strings.Contains(err.Error(), password) {
		t.Fatalf("error leaks the password: %v", err)
	}
	if !strings.Contains(err.Error(), "AUTH failed") {
		t.Errorf("error should name the stage, got: %v", err)
	}
	if got := srv.got(); len(got) != 0 {
		t.Errorf("server received %d messages despite rejected auth, want 0", len(got))
	}
}

// TestCredentialsWithoutAdvertisedAuthIsTypedRefusal:配置了凭据而服务器
// 不宣告 AUTH → typed 拒绝,绝不悄悄匿名发送。
func TestCredentialsWithoutAdvertisedAuthIsTypedRefusal(t *testing.T) {
	cert := selfCert(t)
	srv := &fakeSMTP{
		advertiseStartTLS: true,
		tlsConfig:         &tls.Config{Certificates: []tls.Certificate{cert}},
	}
	host, port := splitAddr(t, srv.start(t))
	s := newSender(t, host, port, PolicyRequireStartTLS, func(c *Config) {
		c.Username, c.Password = "naslo", "pw"
	})

	err := s.Send(context.Background(), Message{To: "ops@test.local", Subject: "s", Body: "b", IdempotencyKey: "k"})
	if err == nil {
		t.Fatal("Send must refuse to send unauthenticated when credentials are configured")
	}
	if !strings.Contains(err.Error(), "does not advertise AUTH") {
		t.Errorf("refusal must carry the reason, got: %v", err)
	}
	if got := srv.got(); len(got) != 0 {
		t.Errorf("server received %d messages, want 0", len(got))
	}
}

// TestPlainConnectionRefusesAuthToRemoteHost:凭据面永不降级——非加密
// 连接、非 loopback 目标时拒绝 AUTH(守卫按 IP 判定,"localhost" 字样
// 不构成豁免)。
func TestPlainConnectionRefusesAuthToRemoteHost(t *testing.T) {
	for host, want := range map[string]bool{
		"127.0.0.1":        true,
		"::1":              true,
		"localhost":        false, // 名字不是豁免:只认裸 loopback IP
		"relay.test":       false,
		"not-an-ip":        false,
		"192.168.1.10":     false,
		"::ffff:127.0.0.1": true,
	} {
		if got := isLoopbackHost(host); got != want {
			t.Errorf("isLoopbackHost(%q) = %v, want %v", host, got, want)
		}
	}
}

// TestSingleAttemptPerSend 钉死「渠道不内置重试」:坏中继(受理即断)时
// Send 恰好拨号一次即失败;有界重试归 notify 域 worker(§11.3)。
func TestSingleAttemptPerSend(t *testing.T) {
	srv := &fakeSMTP{closeOnConnect: true}
	host, port := splitAddr(t, srv.start(t))
	s := newSender(t, host, port, PolicyAllowPlaintext, nil)

	err := s.Send(context.Background(), Message{To: "ops@test.local", Subject: "s", Body: "b", IdempotencyKey: "k"})
	if err == nil {
		t.Fatal("Send must fail against a broken relay")
	}
	if conns, _ := srv.count(); conns != 1 {
		t.Fatalf("conns = %d, want 1 (no internal retry in the channel)", conns)
	}
}

// TestHeaderInjectionRejectedWithoutDialing:CR/LF 进收件地址是 SMTP
// 命令注入,形状校验在拨号之前 typed 拒绝,一条连接都不发生。
func TestHeaderInjectionRejectedWithoutDialing(t *testing.T) {
	srv := &fakeSMTP{}
	host, port := splitAddr(t, srv.start(t))
	s := newSender(t, host, port, PolicyAllowPlaintext, nil)

	injected := "ops@test.local\r\nBcc: victim@test.local"
	err := s.Send(context.Background(), Message{To: injected, Subject: "s", Body: "b", IdempotencyKey: "k"})
	if err == nil {
		t.Fatal("injected recipient must be rejected")
	}
	if !strings.Contains(err.Error(), "single-line") {
		t.Errorf("rejection must name the shape violation, got: %v", err)
	}
	if conns, _ := srv.count(); conns != 0 {
		t.Fatalf("conns = %d, want 0 (refused before dialing)", conns)
	}
}

// TestUnreachableRelayIsSingleFailure:连接层失败(对端不存在)也是一次
// 尝试一次失败,原因如实(端口族、系统原因)。
func TestUnreachableRelayIsSingleFailure(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Skipf("no bindable port: %v", err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	_ = l.Close() // 立刻关闭:无人监听的端口

	s := newSender(t, "127.0.0.1", port, PolicyRequireStartTLS, func(c *Config) { c.Timeout = 2 * time.Second })
	err = s.Send(context.Background(), Message{To: "ops@test.local", Subject: "s", Body: "b", IdempotencyKey: "k"})
	if err == nil {
		t.Fatal("Send must fail against a closed port")
	}
	if destinationPermanent(err) {
		t.Fatalf("network failure must remain transient: %v", err)
	}
	if !strings.Contains(err.Error(), "dial") {
		t.Errorf("error should name the stage, got: %v", err)
	}
}

// TestFixedNowDoesNotExpireConnectionDeadline(定时炸弹钉测,naslo-uty.6
// 引爆后补):注入的固定时钟只属于消息头(Date),绝不能参与真实连接的
// deadline。历史缺陷:deadline 取 cfg.Now()+Timeout,固定 Now 被真实时间
// 越过后的每一次 dial 都立即 i/o timeout——13 例同形红、且随钟走"自动"
// 恢复/复发的假象。此处把 Now 钉在一个早已过去的时刻,Send 必须照常送达;
// 若有人再把注入时钟接回 deadline,本测立即红。
func TestFixedNowDoesNotExpireConnectionDeadline(t *testing.T) {
	srv := &fakeSMTP{}
	host, port := splitAddr(t, srv.start(t))
	s := newSender(t, host, port, PolicyAllowPlaintext, func(c *Config) {
		c.Now = func() time.Time { return time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC) }
	})
	if err := s.Send(context.Background(), Message{
		To: "ops@test.local", Subject: "s", Body: "b", IdempotencyKey: "k-fixed-now",
	}); err != nil {
		t.Fatalf("Send with a long-past injected Now must still deliver: %v", err)
	}
	if got := srv.got(); len(got) != 1 {
		t.Fatalf("delivered %d messages, want 1", len(got))
	}
}

// TestContextDeadlineIsHonored:调用方更早的 deadline 收紧投递时限,
// 超时以错误如实上抛(结果不明≠未送达,语义归 worker)。
func TestContextDeadlineIsHonored(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Skipf("no bindable port: %v", err)
	}
	defer l.Close() //nolint:revive // 测试生命周期
	port := l.Addr().(*net.TCPAddr).Port
	// 黑洞连接:受理但不对话,直到客户端 deadline。
	done := make(chan struct{})
	go func() {
		conn, _ := l.Accept()
		<-done
		if conn != nil {
			_ = conn.Close()
		}
	}()
	t.Cleanup(func() { close(done) })

	s := newSender(t, "127.0.0.1", port, PolicyRequireStartTLS, func(c *Config) { c.Timeout = time.Minute })
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	start := time.Now()
	err = s.Send(ctx, Message{To: "ops@test.local", Subject: "s", Body: "b", IdempotencyKey: "k"})
	if err == nil {
		t.Fatal("Send must fail on a silent relay")
	}
	if elapsed := time.Since(start); elapsed > 10*time.Second {
		t.Fatalf("Send ignored the caller deadline: took %v", elapsed)
	}
}

func TestConfigValidation(t *testing.T) {
	good := Config{Host: "relay.test", Port: 587, From: "naslo@test.local"}
	base, err := New(good)
	if err != nil {
		t.Fatalf("baseline config rejected: %v", err)
	}
	if base.cfg.Timeout != DefaultTimeout {
		t.Errorf("zero timeout must default to %v, got %v", DefaultTimeout, base.cfg.Timeout)
	}
	if base.tlsBase.MinVersion != tls.VersionTLS12 {
		t.Errorf("default MinVersion = %#x, want TLS 1.2", base.tlsBase.MinVersion)
	}
	cases := []struct {
		name string
		mut  func(*Config)
	}{
		{"empty host", func(c *Config) { c.Host = "" }},
		{"oversized host", func(c *Config) { c.Host = strings.Repeat("h", 256) }},
		{"port zero", func(c *Config) { c.Port = 0 }},
		{"port high", func(c *Config) { c.Port = 70000 }},
		{"empty from", func(c *Config) { c.From = "" }},
		{"multiline from", func(c *Config) { c.From = "a@b\r\nX: y" }},
		{"negative timeout", func(c *Config) { c.Timeout = -time.Second }},
		{"TLS floor", func(c *Config) {
			c.TLSConfig = &tls.Config{MinVersion: tls.VersionTLS11} // 拒绝低于基线的参数
		}},
	}
	for _, tc := range cases {
		cfg := good
		tc.mut(&cfg)
		if _, err := New(cfg); err == nil {
			t.Errorf("%s: config must be rejected", tc.name)
		}
	}
	// 注入 TLSConfig 的下限放行 1.2 及以上,且不改动调用方的原值。
	src := &tls.Config{MinVersion: tls.VersionTLS12}
	s, err := New(Config{Host: "relay.test", Port: 25, From: "a@b", TLSConfig: src})
	if err != nil {
		t.Fatalf("injected TLS1.2 config rejected: %v", err)
	}
	if s.tlsBase == src {
		t.Error("injected TLSConfig must be cloned, not aliased")
	}
}

// TestSendShapeValidationTable 表驱动钉消息形状门(渠道局部上限,
// CRLF 拒绝在拨号之前)。
func TestSendShapeValidationTable(t *testing.T) {
	srv := &fakeSMTP{}
	host, port := splitAddr(t, srv.start(t))
	s := newSender(t, host, port, PolicyAllowPlaintext, nil)

	cases := []struct {
		name string
		msg  Message
	}{
		{"empty to", Message{To: "", Subject: "s", Body: "b", IdempotencyKey: "k"}},
		{"oversized to", Message{To: "x@" + strings.Repeat("a", 400), Subject: "s", Body: "b", IdempotencyKey: "k"}},
		{"empty key", Message{To: "a@b", Subject: "s", Body: "b", IdempotencyKey: ""}},
		{"oversized key", Message{To: "a@b", Subject: "s", Body: "b", IdempotencyKey: strings.Repeat("k", 257)}},
		{"multiline subject", Message{To: "a@b", Subject: "s\r\nBcc: x", Body: "b", IdempotencyKey: "k"}},
		{"oversized body", Message{To: "a@b", Subject: "s", Body: strings.Repeat("b", 65<<10), IdempotencyKey: "k"}},
	}
	for _, tc := range cases {
		if err := s.Send(context.Background(), tc.msg); err == nil {
			t.Errorf("%s: must be rejected", tc.name)
		}
	}
	if conns, _ := srv.count(); conns != 0 {
		t.Fatalf("conns = %d, want 0 (shape refusals never dial)", conns)
	}
	// 合法形状仍然通过(证明拒绝不是一刀切)。
	if err := s.Send(context.Background(), Message{To: "a@b", Subject: "s", Body: "b", IdempotencyKey: "k"}); err != nil {
		t.Errorf("valid message rejected: %v", err)
	}
}

// TestServerRefusalCarriesRemoteReason:远端 5xx 文本逐字进入错误
// (worker 把它记进 last_error——「渠道不可用时显示原因」的呈现链)。
func TestServerRefusalCarriesRemoteReason(t *testing.T) {
	srv := &fakeSMTP{requireAuth: true} // 未 AUTH → MAIL FROM 被 530 拒绝
	host, port := splitAddr(t, srv.start(t))
	s := newSender(t, host, port, PolicyAllowPlaintext, nil)

	err := s.Send(context.Background(), Message{To: "a@b", Subject: "s", Body: "b", IdempotencyKey: "k"})
	if err == nil {
		t.Fatal("Send must fail when the relay refuses MAIL FROM")
	}
	if !strings.Contains(err.Error(), "530") || !strings.Contains(err.Error(), "authentication required") {
		t.Errorf("error must carry the remote refusal verbatim, got: %v", err)
	}
}

// TestQEncodingKeepsUTF8SubjectIntact:非 ASCII 主题经 RFC 2047 编码后
// 在服务器侧仍可还原(不丢字、不走私裸控制字节)。
func TestQEncodingKeepsUTF8SubjectIntact(t *testing.T) {
	srv := &fakeSMTP{}
	host, port := splitAddr(t, srv.start(t))
	s := newSender(t, host, port, PolicyAllowPlaintext, nil)

	subject := "磁盘阵列降级 — disk degraded"
	if err := s.Send(context.Background(), Message{To: "a@b", Subject: subject, Body: "b", IdempotencyKey: "k"}); err != nil {
		t.Fatalf("Send: %v", err)
	}
	got := srv.got()
	if len(got) != 1 {
		t.Fatalf("delivered %d, want 1", len(got))
	}
	dec := new(mime.WordDecoder)
	lines := strings.Split(got[0].data, "\r\n")
	for _, l := range lines {
		if rest, ok := strings.CutPrefix(l, "Subject: "); ok {
			decoded, err := dec.DecodeHeader(rest)
			if err != nil {
				t.Fatalf("decode subject %q: %v", rest, err)
			}
			if decoded != subject {
				t.Fatalf("subject round-trip = %q, want %q", decoded, subject)
			}
			return
		}
	}
	t.Fatalf("no Subject header in:\n%s", got[0].data)
}

func splitAddr(t *testing.T, addr string) (host string, port int) {
	t.Helper()
	h, p, err := net.SplitHostPort(addr)
	if err != nil {
		t.Fatalf("split %q: %v", addr, err)
	}
	n := 0
	if _, scanErr := fmt.Sscan(p, &n); scanErr != nil {
		t.Fatalf("port %q: %v", p, scanErr)
	}
	return h, n
}
