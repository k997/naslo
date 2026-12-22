package smtpmail

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"testing"
	"time"
)

func destinationPermanent(err error) bool {
	var refused *DestinationRefused
	return errors.As(err, &refused) && refused.Permanent()
}

func TestRelayAddressAuthorization(t *testing.T) {
	for _, ip := range []string{"127.0.0.1", "::1", "10.1.2.3", "172.16.0.1", "192.168.1.2", "fd00::1", "100.64.0.1"} {
		t.Run(ip, func(t *testing.T) {
			p, err := newRelayPolicy(ip, nil)
			if err != nil {
				t.Fatal(err)
			}
			if err := p.check(netip.MustParseAddr(ip)); err != nil {
				t.Fatal(err)
			}
			if err := p.check(netip.MustParseAddr("8.8.8.8")); !destinationPermanent(err) {
				t.Fatalf("different address: %v", err)
			}
			p, err = newRelayPolicy("relay.test", nil)
			if err != nil {
				t.Fatal(err)
			}
			if err := p.check(netip.MustParseAddr(ip)); !destinationPermanent(err) {
				t.Fatalf("unlisted hostname: %v", err)
			}
		})
	}
	for _, ip := range []string{"0.0.0.0", "::", "224.0.0.1", "ff02::1", "255.255.255.255", "169.254.1.1", "fe80::1", "fe80::1%eth0", "::1%lo", "::ffff:169.254.1.1", "::ffff:255.255.255.255", "0.1.2.3", "250.1.2.3", "192.0.2.1", "198.51.100.1", "203.0.113.1", "::ffff:0.1.2.3", "::ffff:240.1.2.3"} {
		t.Run("reserved/"+ip, func(t *testing.T) {
			if _, err := newRelayPolicy("relay.test", []string{ip}); !destinationPermanent(err) {
				t.Fatalf("allowlist: %v", err)
			}
			p, err := newRelayPolicy(ip, nil)
			if err != nil {
				t.Fatal(err)
			}
			if err := p.check(netip.MustParseAddr(ip)); !destinationPermanent(err) {
				t.Fatalf("literal: %v", err)
			}
		})
	}
	for _, ip := range []string{"10.0.0.0/8", "relay.test", "", "not-an-ip"} {
		if _, err := newRelayPolicy("relay.test", []string{ip}); err == nil {
			t.Fatalf("accepted %q", ip)
		}
	}
	p, err := newRelayPolicy("relay.test", []string{"127.0.0.1", "::ffff:10.1.2.3"})
	if err != nil {
		t.Fatal(err)
	}
	for _, ip := range []string{"::ffff:127.0.0.1", "10.1.2.3"} {
		if err := p.check(netip.MustParseAddr(ip)); err != nil {
			t.Fatal(err)
		}
	}
}

func TestRelayPreflightAllAnswersAndTransientDNS(t *testing.T) {
	p, err := newRelayPolicy("relay.test", []string{"10.1.2.3", "fd00::1"})
	if err != nil {
		t.Fatal(err)
	}
	lookup := func(ips ...string) func(context.Context, string) ([]net.IP, error) {
		return func(context.Context, string) ([]net.IP, error) {
			var out []net.IP
			for _, ip := range ips {
				out = append(out, net.ParseIP(ip))
			}
			return out, nil
		}
	}
	if err := p.preflight(context.Background(), "relay.test", lookup("10.1.2.3", "fd00::1")); err != nil {
		t.Fatal(err)
	}
	for _, ips := range [][]string{{"10.1.2.3", "8.8.8.8"}, {"8.8.8.8", "fd00::1"}} {
		if err := p.preflight(context.Background(), "relay.test", lookup(ips...)); !destinationPermanent(err) {
			t.Fatalf("mixed: %v", err)
		}
	}
	for _, lookup := range []func(context.Context, string) ([]net.IP, error){lookup(), func(context.Context, string) ([]net.IP, error) {
		return nil, &net.DNSError{Err: "temporary resolver failure", IsTemporary: true}
	}} {
		if err := p.preflight(context.Background(), "relay.test", lookup); err == nil || destinationPermanent(err) {
			t.Fatalf("DNS must remain transient: %v", err)
		}
	}
	publicPolicy, err := newRelayPolicy("relay.test", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := publicPolicy.preflight(context.Background(), "relay.test", lookup("8.8.8.8", "2001:4860:4860::8888")); err != nil {
		t.Fatal(err)
	}
	if err := publicPolicy.preflight(context.Background(), "relay.test", lookup("8.8.8.8", "10.1.2.3")); !destinationPermanent(err) {
		t.Fatalf("mixed public/private answers: %v", err)
	}
}

func TestRelayDNSSharesSendDeadline(t *testing.T) {
	s := newSender(t, "relay.test", 2525, PolicyAllowPlaintext, func(c *Config) { c.Timeout = 20 * time.Millisecond })
	s.lookupIP = func(ctx context.Context, _ string) ([]net.IP, error) { <-ctx.Done(); return nil, ctx.Err() }
	err := s.Send(context.Background(), Message{To: "to@test.local", IdempotencyKey: "bounded-dns"})
	if !errors.Is(err, context.DeadlineExceeded) || destinationPermanent(err) {
		t.Fatalf("Send: %v", err)
	}
}

// The preflight answer is public, but DialContext resolves localhost to the
// real listening socket. Control must refuse before TCP can reach Accept.
func TestSendRechecksRealSocketBeforeConnect(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	port := l.Addr().(*net.TCPAddr).Port
	s := newSender(t, "localhost", port, PolicyAllowPlaintext, nil)
	s.lookupIP = func(context.Context, string) ([]net.IP, error) { return []net.IP{net.ParseIP("8.8.8.8")}, nil }
	err = s.Send(context.Background(), Message{To: "to@test.local", IdempotencyKey: "rebinding"})
	if !destinationPermanent(err) {
		t.Fatalf("Send: %v", err)
	}
	if err := l.(*net.TCPListener).SetDeadline(time.Now().Add(50 * time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	c, err := l.Accept()
	if err == nil {
		c.Close()
		t.Fatal("forbidden destination accepted TCP connection")
	}
	var ne net.Error
	if !errors.As(err, &ne) || !ne.Timeout() {
		t.Fatalf("Accept: %v", err)
	}
}

func TestSendDNSFailureMakesZeroConnections(t *testing.T) {
	for _, empty := range []bool{true, false} {
		srv := &fakeSMTP{}
		address := srv.start(t)
		_, portText, _ := net.SplitHostPort(address)
		port, _ := strconv.Atoi(portText)
		s := newSender(t, "localhost", port, PolicyAllowPlaintext, func(c *Config) { c.RelayIPs = []string{"127.0.0.1", "::1"} })
		s.lookupIP = func(context.Context, string) ([]net.IP, error) {
			if empty {
				return nil, nil
			}
			return nil, &net.DNSError{Err: "DNS down", IsTemporary: true}
		}
		err := s.Send(context.Background(), Message{To: "to@test.local", IdempotencyKey: "dns"})
		if err == nil || destinationPermanent(err) {
			t.Fatalf("Send: %v", err)
		}
		if conns, _ := srv.count(); conns != 0 {
			t.Fatalf("connections=%d", conns)
		}
	}
}

func TestAllowedHostnameRetainsTLSIdentity(t *testing.T) {
	for _, matching := range []bool{true, false} {
		t.Run(strconv.FormatBool(matching), func(t *testing.T) {
			var names []string
			if matching {
				names = []string{"localhost"}
			}
			cert := selfCert(t, names...)
			parsed, err := x509.ParseCertificate(cert.Certificate[0])
			if err != nil {
				t.Fatal(err)
			}
			roots := x509.NewCertPool()
			roots.AddCert(parsed)
			srv := &fakeSMTP{advertiseStartTLS: true, tlsConfig: &tls.Config{Certificates: []tls.Certificate{cert}}}
			_, port := splitAddr(t, srv.start(t))
			s := newSender(t, "localhost", port, PolicyRequireStartTLS, func(c *Config) {
				c.RelayIPs = []string{"127.0.0.1", "::1"}
				c.TLSConfig = &tls.Config{RootCAs: roots}
			})
			err = s.Send(context.Background(), Message{To: "to@test.local", IdempotencyKey: "hostname-tls"})
			if matching && err != nil {
				t.Fatal(err)
			}
			if !matching && (err == nil || !strings.Contains(err.Error(), "certificate")) {
				t.Fatalf("IP-only cert must fail hostname identity: %v", err)
			}
			if !matching && len(srv.got()) != 0 {
				t.Fatal("message sent despite wrong TLS identity")
			}
		})
	}
}

func TestAllowedLoopbackHostnameDoesNotAuthorizePlaintextAUTH(t *testing.T) {
	srv := &fakeSMTP{advertiseAuth: true}
	_, port := splitAddr(t, srv.start(t))
	s := newSender(t, "localhost", port, PolicyAllowPlaintext, func(c *Config) {
		c.RelayIPs = []string{"127.0.0.1", "::1"}
		c.Username = "user"
		c.Password = "secret"
	})
	err := s.Send(context.Background(), Message{To: "to@test.local", IdempotencyKey: "auth"})
	if err == nil || !strings.Contains(err.Error(), "refusing AUTH") {
		t.Fatalf("Send: %v", err)
	}
	if len(srv.got()) != 0 {
		t.Fatal("message sent despite AUTH refusal")
	}
	srv.mu.Lock()
	defer srv.mu.Unlock()
	if srv.authed != 0 {
		t.Fatal("AUTH was sent to hostname over plaintext")
	}
}
