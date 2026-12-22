package smtpmail

// SMTP 渠道的发送面:配置校验 → 连接 → (按策略)STARTTLS → (可选)
// AUTH → MAIL/RCPT/DATA。一次 Send 恰好一次投递尝试(重试归 notify 域
// worker,见 doc.go「重试语义的落点」);凭据文本永不进入任何错误。

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"fmt"
	"mime"
	"net"
	"net/smtp"
	"strconv"
	"strings"
	"time"

	"naslo/internal/errs"
)

// 渠道局部常数(§11.3 薄渠道;上限是渠道自己的形状门,比域宽——渠道
// 不重复域的校验,只挡注定走不出去的载荷)。
const (
	// DefaultTimeout 是单次投递的整连接时限(dial 到 QUIT)。有界等待:
	// 挂起的中继不能吊死 worker 的 SENDING 租约预算。
	DefaultTimeout = 30 * time.Second
	// minTLSVersion 是 TLS 下限(identity-security「TLS 下限行为级钉死」;
	// TLS 1.0/1.1 已不作为协商目标)。
	minTLSVersion = tls.VersionTLS12
	maxAddrLen    = 320 // RFC 5321 path 上限(local ≤64 + "@" + domain ≤255)
	maxSubjectLen = 4096
	maxBodyLen    = 64 << 10
	maxKeyLen     = 256
	helloName     = "localhost" // EHLO 自报名:握手礼节,不承载身份
)

// TLSPolicy 是 STARTTLS 策略。零值是安全缺省(裁决见 doc.go)。
type TLSPolicy int

const (
	// PolicyRequireStartTLS(零值/缺省):服务器不宣告 STARTTLS 即 typed
	// 拒绝,不静默明文发送。
	PolicyRequireStartTLS TLSPolicy = iota
	// PolicyAllowPlaintext:装配层的显式选择(如 loopback 中继)——不宣告
	// STARTTLS 时放行明文;宣告时仍然升级。凭据面不受本策略影响。
	PolicyAllowPlaintext
)

// String renders the policy for error texts (如实呈现用了哪个策略)。
func (p TLSPolicy) String() string {
	switch p {
	case PolicyAllowPlaintext:
		return "allow-plaintext"
	default:
		return "require-starttls"
	}
}

// Config 是装配层注入的渠道配置。凭据(Username/Password)只住在这里,
// 永不进错误文本、日志或消息载荷。
type Config struct {
	// Host 是 SMTP 中继主机名或 IP。必填。
	Host string
	// RelayIPs authorizes exact DNS answers; CIDR ranges are not accepted.
	// A literal Host authorizes only itself, independently of this list.
	RelayIPs []string
	// Port 是中继端口(1..65535,常见 25/465/587)。必填。
	Port int
	// From 是信封与 From: 头的发件地址。必填。
	From string
	// Username/Password 是可选的 AUTH 凭据;Username 为空 = 匿名中继。
	Username string
	Password string
	// TLSPolicy 缺省(零值)= PolicyRequireStartTLS。
	TLSPolicy TLSPolicy
	// TLSConfig 可选注入(测试/装配特例);nil = 按 Host 构造。注入值的
	// MinVersion 低于 1.2 会被构造期拒绝(拒绝低于基线的参数,同 Argon2
	// 参数下限纪律)。
	TLSConfig *tls.Config
	// Timeout 是单次投递时限;0 = DefaultTimeout,负值构造期拒绝。
	Timeout time.Duration
	// Now 提供 Date: 头的时钟;nil = time.Now。测试注入。
	Now func() time.Time
}

// Sender 是配置好的 SMTP 渠道。值语义,可并发复用。
type Sender struct {
	cfg     Config
	tlsBase *tls.Config
	relay   relayPolicy
	// lookupIP is the package-local preflight seam; dialing always uses the
	// real net.Dialer with Control, even when tests replace this lookup.
	lookupIP func(context.Context, string) ([]net.IP, error)
}

// New 校验配置并构造 Sender。形状违规是装配错误 → typed
// SCHEMA_INVALID,启动期暴露,不留给第一次发送。
func New(cfg Config) (*Sender, error) {
	if cfg.Host == "" || len(cfg.Host) > 255 {
		return nil, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("smtpmail: host must be 1..255 bytes, got %d", len(cfg.Host)))
	}
	if containsNewline(cfg.Host) {
		return nil, errs.E(errs.CodeSchemaInvalid, "smtpmail: host must be single-line")
	}
	if cfg.Port < 1 || cfg.Port > 65535 {
		return nil, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("smtpmail: port %d is not in 1-65535", cfg.Port))
	}
	if err := validateAddr("from", cfg.From); err != nil {
		return nil, err
	}
	if cfg.Timeout < 0 {
		return nil, errs.E(errs.CodeSchemaInvalid, "smtpmail: timeout must not be negative")
	}
	if cfg.Timeout == 0 {
		cfg.Timeout = DefaultTimeout
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	base := cfg.TLSConfig
	if base != nil {
		if base.MinVersion != 0 && base.MinVersion < minTLSVersion {
			return nil, errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("smtpmail: injected TLSConfig MinVersion 0x%03x is below the floor TLS 1.2", base.MinVersion))
		}
		base = base.Clone()
	}
	if base == nil {
		base = &tls.Config{}
	}
	if base.MinVersion == 0 {
		base.MinVersion = minTLSVersion
	}
	relay, err := newRelayPolicy(cfg.Host, cfg.RelayIPs)
	if err != nil {
		return nil, err
	}
	return &Sender{cfg: cfg, tlsBase: base, relay: relay,
		lookupIP: func(ctx context.Context, host string) ([]net.IP, error) {
			return net.DefaultResolver.LookupIP(ctx, "ip", host)
		}}, nil
}

// Message 是一条待投递的通知消息(本包自己的载荷形状;组装层把
// notify.Notification 投影到它)。
type Message struct {
	// To 是收件地址(RCPT TO 与 To: 头)。
	To string
	// Subject 是单行主题;非 ASCII 经 RFC 2047 Q 编码。
	Subject string
	// Body 是正文,允许换行;写出时规范化为 CRLF。
	Body string
	// IdempotencyKey 是 at-least-once 去重键(同键重发不是新通知)。
	IdempotencyKey string
}

// Send 投递一条消息:恰好一次连接、一次投递尝试。任何失败(含策略
// 拒绝、远端 5xx、超时)以携带原因的 error 返回;原因文本由调用方
// (notify worker)逐字记入站内记录的 last_error——§11.3「渠道不可用
// 时显示原因」的呈现链,本包的义务是把原因说清楚,不吞错。
func (s *Sender) Send(ctx context.Context, m Message) error {
	if err := validateAddr("to", m.To); err != nil {
		return err
	}
	if len(m.Subject) > maxSubjectLen {
		return errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("smtpmail: subject is %d bytes, max %d", len(m.Subject), maxSubjectLen))
	}
	if containsNewline(m.Subject) {
		return errs.E(errs.CodeSchemaInvalid, "smtpmail: subject must be single-line")
	}
	if len(m.Body) > maxBodyLen {
		return errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("smtpmail: body is %d bytes, max %d", len(m.Body), maxBodyLen))
	}
	if m.IdempotencyKey == "" || len(m.IdempotencyKey) > maxKeyLen || containsNewline(m.IdempotencyKey) {
		return errs.E(errs.CodeSchemaInvalid,
			"smtpmail: idempotency key must be 1..256 bytes, single-line")
	}

	// 截止时刻:调用方 deadline 与 Timeout 取较早者(有界等待)。
	// deadline 必须用真实时钟(time.Now,带 monotonic 读数)——cfg.Now 是
	// 消息头时间戳的测试注入点(Date 头),拿它算真实连接的 deadline 会造
	// 出定时炸弹:注入固定时钟的测试(以及任何把 Now 钉在过去/未来的调用
	// 方)会在真实时间越过固定值后让每一次 dial 立即 i/o timeout
	// (naslo-uty.6 收口后引爆,13 例同形 dial timeout,根因即此)。
	deadline := time.Now().Add(s.cfg.Timeout)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	dialCtx, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()
	if err := s.relay.preflight(dialCtx, s.cfg.Host, s.lookupIP); err != nil {
		return err
	}
	dialer := &net.Dialer{Timeout: s.cfg.Timeout, Deadline: deadline, Control: s.relay.control}
	conn, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(s.cfg.Host, strconv.Itoa(s.cfg.Port)))
	if err != nil {
		return fmt.Errorf("smtpmail: dial %s: %w", net.JoinHostPort(s.cfg.Host, strconv.Itoa(s.cfg.Port)), err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(deadline)

	c, err := smtp.NewClient(conn, s.cfg.Host)
	if err != nil {
		return fmt.Errorf("smtpmail: handshake: %w", err)
	}
	if err := c.Hello(helloName); err != nil {
		return fmt.Errorf("smtpmail: EHLO: %w", err)
	}

	tlsUpgraded, err := s.applyTLSPolicy(c)
	if err != nil {
		return err
	}
	if err := s.authenticate(c, tlsUpgraded); err != nil {
		return err
	}
	return s.deliver(c, m)
}

// applyTLSPolicy 执行 STARTTLS 裁决(doc.go):要求策略下,服务器不宣告
// 即拒绝——「渠道不可用」与「为什么」一起如实上抛,不静默明文。拒绝是
// 渠道运行态事实不是调用方 schema 错,故用携带原因的普通错误(与远端
// 5xx 同一呈现路径:notify worker 逐字记入站内记录)。放行策略下宣告了
// 也照常升级(能用加密就加密)。返回是否已升级。
func (s *Sender) applyTLSPolicy(c *smtp.Client) (bool, error) {
	offered, _ := c.Extension("STARTTLS")
	if !offered {
		if s.cfg.TLSPolicy == PolicyAllowPlaintext {
			return false, nil // 显式放行:如实的选择,不是降级事故
		}
		return false, fmt.Errorf("smtpmail: server %s does not advertise STARTTLS; refusing to send in plaintext (policy %s)",
			s.cfg.Host, s.cfg.TLSPolicy)
	}
	cfg := s.tlsBase.Clone()
	if cfg.ServerName == "" {
		cfg.ServerName = s.cfg.Host
	}
	if err := c.StartTLS(cfg); err != nil {
		return false, fmt.Errorf("smtpmail: STARTTLS with %s: %w", s.cfg.Host, err)
	}
	return true, nil
}

// authenticate 执行可选 AUTH。凭据面纪律:配置了凭据而服务器不宣告
// AUTH → typed 拒绝(不悄悄匿名发送);非加密连接且目标非 loopback →
// 拒绝发送凭据(凭据只在 STARTTLS 之后上路;loopback 豁免=明文面纪律)。
// 错误文本永不携带 Password。
func (s *Sender) authenticate(c *smtp.Client, tlsUpgraded bool) error {
	if s.cfg.Username == "" {
		return nil
	}
	offered, _ := c.Extension("AUTH")
	if !offered {
		return fmt.Errorf("smtpmail: server %s does not advertise AUTH; configured credentials are unusable, refusing to send unauthenticated",
			s.cfg.Host)
	}
	if !tlsUpgraded && !isLoopbackHost(s.cfg.Host) {
		return fmt.Errorf("smtpmail: refusing AUTH over a plaintext connection to %s; credentials are only sent after STARTTLS or to an explicit loopback relay",
			s.cfg.Host)
	}
	if err := c.Auth(smtp.PlainAuth("", s.cfg.Username, s.cfg.Password, s.cfg.Host)); err != nil {
		return fmt.Errorf("smtpmail: AUTH failed for %s: %w", s.cfg.Host, err)
	}
	return nil
}

// deliver 走 MAIL FROM / RCPT TO / DATA。远端拒绝逐字透传(状态码与
// 响应文本是渠道不可用的证据);DATA 载荷按 MIME 组头,正文 CRLF 化。
func (s *Sender) deliver(c *smtp.Client, m Message) error {
	if err := c.Mail(s.cfg.From); err != nil {
		return fmt.Errorf("smtpmail: MAIL FROM refused: %w", err)
	}
	if err := c.Rcpt(m.To); err != nil {
		return fmt.Errorf("smtpmail: RCPT TO %s refused: %w", m.To, err)
	}
	w, err := c.Data()
	if err != nil {
		return fmt.Errorf("smtpmail: DATA refused: %w", err)
	}
	if _, err := w.Write(renderMessage(s.cfg, m)); err != nil {
		_ = w.Close()
		return fmt.Errorf("smtpmail: write message: %w", err)
	}
	if err := w.Close(); err != nil {
		return fmt.Errorf("smtpmail: end of DATA refused: %w", err)
	}
	return c.Quit()
}

// renderMessage 组 RFC 5322 头 + 正文(CRLF 行尾)。Message-ID 由幂等键
// 派生(同键同 ID:at-least-once 重发在 SMTP 语义里也是同一条消息);
// Subject 与幂等键头经 RFC 2047 Q 编码——任意 UTF-8 内容进不了裸头,
// 头注入(CRLF)在更早的形状校验已被拒绝。
func renderMessage(cfg Config, m Message) []byte {
	from := cfg.From
	var b strings.Builder
	b.WriteString("From: " + from + "\r\n")
	b.WriteString("To: " + m.To + "\r\n")
	b.WriteString("Subject: " + mime.QEncoding.Encode("UTF-8", m.Subject) + "\r\n")
	b.WriteString("Date: " + cfg.Now().UTC().Format(time.RFC1123Z) + "\r\n")
	b.WriteString("Message-ID: <" + messageIDLocalPart(m.IdempotencyKey) + "@" + fromDomain(from) + ">\r\n")
	b.WriteString("X-Naslo-Idempotency-Key: " + mime.QEncoding.Encode("UTF-8", m.IdempotencyKey) + "\r\n")
	b.WriteString("MIME-Version: 1.0\r\n")
	b.WriteString("Content-Type: text/plain; charset=\"utf-8\"\r\n")
	b.WriteString("Content-Transfer-Encoding: 8bit\r\n\r\n")
	b.WriteString(crlfBody(m.Body))
	b.WriteString("\r\n")
	return []byte(b.String())
}

// messageIDLocalPart 从幂等键派生稳定的 Message-ID 本部:sha256 前 32 个
// 十六进制字符。键可能携带非 ASCII,不能直接进 Message-ID。
func messageIDLocalPart(key string) string {
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:])[:32]
}

// fromDomain 取发件地址的域部做 Message-ID 的域;不合形状时落回常量。
func fromDomain(from string) string {
	at := strings.LastIndexByte(from, '@')
	if at < 0 || at == len(from)-1 {
		return "naslo.local"
	}
	d := from[at+1:]
	for _, r := range d {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9',
			r == '.', r == '-':
		default:
			return "naslo.local"
		}
	}
	return d
}

// crlfBody 把正文行尾规范化为 CRLF:先折 \r\n→\n 再 \n→\r\n, Lone \r
// 与裸 \r\n 不再翻倍(net/smtp 的 DotWriter 负责点填充与终止点)。
func crlfBody(body string) string {
	s := strings.ReplaceAll(body, "\r\n", "\n")
	return strings.ReplaceAll(s, "\n", "\r\n")
}

// validateAddr 挡地址形状:非空、≤320、无控制字符——RCPT TO / MAIL FROM
// 是裸命令参数,CR/LF 在这里就是 SMTP 注入,逐字拒绝。
func validateAddr(label, addr string) error {
	if addr == "" {
		return errs.E(errs.CodeSchemaInvalid, fmt.Sprintf("smtpmail: %s is required", label))
	}
	if len(addr) > maxAddrLen {
		return errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("smtpmail: %s is %d bytes, max %d", label, len(addr), maxAddrLen))
	}
	if containsNewline(addr) {
		return errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("smtpmail: %s must be single-line (control characters refuse: SMTP command injection)", label))
	}
	return nil
}

func containsNewline(s string) bool {
	return strings.ContainsAny(s, "\r\n")
}

// isLoopbackHost 判定 host 是否裸 loopback(明文豁免面)。与装配层
// validatePlainListenAddr 同一条纪律:按 IP 判定,不认 "localhost" 字样。
func isLoopbackHost(host string) bool {
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
