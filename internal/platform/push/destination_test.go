package push

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type observedTransport struct {
	transport *http.Transport
	err       error
}

func (o *observedTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	response, err := o.transport.RoundTrip(r)
	o.err = err
	return response, err
}

func boundarySender(t *testing.T, request string, client *http.Client) *Sender {
	t.Helper()
	var cfg Config
	if request == "apns" || request == "apns-sandbox" {
		key, _ := testAPNsKey(t)
		cfg = Config{Provider: ProviderAPNs, APNSPrivateKey: key, APNSTeamID: testAPNSTeam,
			APNSKeyID: testAPNSKeyID, APNSBundleID: testAPNSTopic, APNSSandbox: request == "apns-sandbox", Client: client}
	} else {
		account, _ := testFCMAccount(t)
		cfg = Config{Provider: ProviderFCM, ServiceAccountJSON: account, Client: client}
	}
	s, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if request == "fcm" {
		s.accessToken = "test-cached-token"
		s.accessExpiry = time.Now().Add(time.Hour)
	}
	return s
}

func TestProductionProviderOriginsRemainFixed(t *testing.T) {
	for _, request := range []string{"oauth", "fcm", "apns", "apns-sandbox"} {
		s := boundarySender(t, request, nil)
		switch request {
		case "oauth":
			if s.oauthURL != "https://oauth2.googleapis.com/token" {
				t.Fatal(s.oauthURL)
			}
		case "fcm":
			if s.fcmURL != "https://fcm.googleapis.com/v1/projects/"+testFCMProject+"/messages:send" {
				t.Fatal(s.fcmURL)
			}
		case "apns":
			if s.apns.endpoint != "https://api.push.apple.com" {
				t.Fatal(s.apns.endpoint)
			}
		case "apns-sandbox":
			if s.apns.endpoint != "https://api.sandbox.push.apple.com" {
				t.Fatal(s.apns.endpoint)
			}
		}
	}
}

func TestAllProviderRequestsRefuseRedirects(t *testing.T) {
	var secondCalls atomic.Int32
	second := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { secondCalls.Add(1); w.WriteHeader(200) }))
	defer second.Close()
	first := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, second.URL, http.StatusTemporaryRedirect)
	}))
	defer first.Close()
	for _, request := range []string{"oauth", "fcm", "apns"} {
		t.Run(request, func(t *testing.T) {
			s := boundarySender(t, request, nil)
			s.oauthURL = first.URL
			s.fcmURL = first.URL
			s.apns.endpoint = first.URL
			if err := s.Send(context.Background(), "device", testPayload()); err == nil {
				t.Fatal("redirect accepted")
			}
			if secondCalls.Load() != 0 {
				t.Fatal("redirect destination received request")
			}
		})
	}
}

// The test CA is trusted, so only provider hostname verification can block
// this certificate. Dialing a local address must not replace the HTTPS name.
func TestDirectTLSRejectsWrongProviderIdentityBeforeApplicationRequest(t *testing.T) {
	var applicationCalls atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { applicationCalls.Add(1); w.WriteHeader(200) }))
	defer srv.Close()
	roots := x509.NewCertPool()
	roots.AddCert(srv.Certificate())
	for _, request := range []string{"oauth", "fcm", "apns"} {
		t.Run(request, func(t *testing.T) {
			transport := &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12},
				DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
					return (&net.Dialer{}).DialContext(ctx, network, srv.Listener.Addr().String())
				}}
			defer transport.CloseIdleConnections()
			observed := &observedTransport{transport: transport}
			s := boundarySender(t, request, &http.Client{Transport: observed})
			if err := s.Send(context.Background(), "device", testPayload()); err == nil {
				t.Fatal("wrong provider certificate accepted")
			}
			var hostnameError x509.HostnameError
			if !errors.As(observed.err, &hostnameError) {
				t.Fatalf("expected provider hostname verification failure, got %v", observed.err)
			}
			if applicationCalls.Load() != 0 {
				t.Fatal("application request reached wrong provider")
			}
		})
	}
}

// ProxyFromEnvironment caches its environment. Isolate this verification in
// a child process, using the production default HTTP client and TLS checks.
func TestEnvironmentCONNECTProxyRejectsWrongProviderCertificate(t *testing.T) {
	if os.Getenv("NASLO_PUSH_PROXY_TEST_CHILD") != "1" {
		executable, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		childCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		cmd := exec.CommandContext(childCtx, executable, "-test.run=^TestEnvironmentCONNECTProxyRejectsWrongProviderCertificate$", "-test.v")
		cmd.Env = append(os.Environ(), "NASLO_PUSH_PROXY_TEST_CHILD=1")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("isolated proxy test: %v\n%s", err, out)
		}
		t.Log(strings.TrimSpace(string(out)))
		return
	}
	var applicationCalls, connectCalls atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { applicationCalls.Add(1); w.WriteHeader(200) }))
	defer srv.Close()
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodConnect {
			t.Error("expected CONNECT")
			w.WriteHeader(400)
			return
		}
		connectCalls.Add(1)
		upstream, err := net.DialTimeout("tcp", srv.Listener.Addr().String(), time.Second)
		if err != nil {
			t.Error(err)
			w.WriteHeader(502)
			return
		}
		client, buffer, err := w.(http.Hijacker).Hijack()
		if err != nil {
			upstream.Close()
			t.Error(err)
			return
		}
		defer client.Close()
		defer upstream.Close()
		_ = client.SetDeadline(time.Now().Add(5 * time.Second))
		_ = upstream.SetDeadline(time.Now().Add(5 * time.Second))
		fmt.Fprint(buffer, "HTTP/1.1 200 Connection Established\r\n\r\n")
		if err := buffer.Flush(); err != nil {
			return
		}
		done := make(chan struct{})
		go func() { _, _ = io.Copy(upstream, buffer); upstream.Close(); close(done) }()
		_, _ = io.Copy(client, upstream)
		client.Close()
		<-done
	}))
	defer proxy.Close()
	t.Setenv("HTTPS_PROXY", proxy.URL)
	t.Setenv("https_proxy", proxy.URL)
	t.Setenv("NO_PROXY", "")
	t.Setenv("no_proxy", "")
	for _, request := range []string{"oauth", "fcm", "apns"} {
		before := connectCalls.Load()
		s := boundarySender(t, request, nil)
		if err := s.Send(context.Background(), "device", testPayload()); err == nil {
			t.Fatalf("%s accepted wrong certificate", request)
		}
		if connectCalls.Load() != before+1 {
			t.Fatalf("%s did not use environment CONNECT proxy", request)
		}
		if applicationCalls.Load() != 0 {
			t.Fatal("application request sent through untrusted TLS tunnel")
		}
	}
}
