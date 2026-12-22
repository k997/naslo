package push

// FCM HTTP v1/APNs fake-server 竖切:请求路径、认证、data-only 五键形状、
// provider 错误分型与单次 Send 单次请求都在本地 httptest 钉测,不发真实
// FCM/APNs 流量。

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"naslo/internal/errs"
)

const (
	testFCMProject = "naslo-test-123"
	testFCMEmail   = "naslo-test@naslo-test-123.iam.gserviceaccount.com"
	testAPNSTeam   = "TEAM123456"
	testAPNSKeyID  = "KEY1234567"
	testAPNSTopic  = "dev.naslo.mobile"
)

func testPayload() Payload {
	return Payload{
		UID: "nt-00000000000000000001", Kind: "ALERT", Severity: "CRITICAL",
		Title: "storage pool degraded", Body: "RAID6 lost a second device",
	}
}

func testFCMAccount(t *testing.T) (string, *rsa.PrivateKey) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate FCM test key: %v", err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatalf("encode FCM test key: %v", err)
	}
	account, err := json.Marshal(fcmAccount{
		Type: "service_account", ProjectID: testFCMProject,
		ClientEmail: testFCMEmail, PrivateKey: string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})),
	})
	if err != nil {
		t.Fatalf("encode FCM test service account: %v", err)
	}
	return string(account), key
}

func testFCMSender(t *testing.T, handler func(*rsa.PrivateKey, *string) http.Handler) (*Sender, *httptest.Server, *rsa.PrivateKey) {
	t.Helper()
	account, key := testFCMAccount(t)
	var endpoint string
	srv := httptest.NewServer(handler(key, &endpoint))
	t.Cleanup(srv.Close)
	endpoint = srv.URL + "/oauth"
	sender, err := New(Config{
		Provider: ProviderFCM, ServiceAccountJSON: account,
		oauthEndpoint: endpoint, fcmEndpoint: srv.URL + "/v1/projects/" + testFCMProject + "/messages:send",
	})
	if err != nil {
		t.Fatalf("New FCM sender: %v", err)
	}
	return sender, srv, key
}

func serveOAuth(w http.ResponseWriter, r *http.Request, key *rsa.PrivateKey, audience string) {
	if r.Method != http.MethodPost || r.URL.Path != "/oauth" ||
		r.Header.Get("Content-Type") != "application/x-www-form-urlencoded" {
		http.Error(w, "unexpected oauth request", http.StatusBadRequest)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "invalid form", http.StatusBadRequest)
		return
	}
	if r.Form.Get("grant_type") != "urn:ietf:params:oauth:grant-type:jwt-bearer" {
		http.Error(w, "invalid grant", http.StatusBadRequest)
		return
	}
	if err := verifyRS256JWT(r.Form.Get("assertion"), key, func(claims map[string]any) bool {
		return claims["iss"] == testFCMEmail && claims["scope"] == fcmScope && claims["aud"] == audience
	}); err != nil {
		http.Error(w, "invalid assertion", http.StatusUnauthorized)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = io.WriteString(w, `{"access_token":"fake-fcm-access","token_type":"Bearer","expires_in":3600}`)
}

func verifyRS256JWT(raw string, key *rsa.PrivateKey, checkClaims func(map[string]any) bool) error {
	parts := strings.Split(raw, ".")
	if len(parts) != 3 {
		return errs.E(errs.CodeSchemaInvalid, "JWT must have three parts")
	}
	var header map[string]any
	headerBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil || json.Unmarshal(headerBytes, &header) != nil || header["alg"] != "RS256" {
		return errs.E(errs.CodeSchemaInvalid, "JWT header invalid")
	}
	claimsBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return err
	}
	var claims map[string]any
	if err := json.Unmarshal(claimsBytes, &claims); err != nil || !checkClaims(claims) {
		return errs.E(errs.CodeSchemaInvalid, "JWT claims invalid")
	}
	signature, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return err
	}
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	return rsa.VerifyPKCS1v15(&key.PublicKey, crypto.SHA256, digest[:], signature)
}

func checkExactStringKeys(t *testing.T, value map[string]any, names ...string) {
	t.Helper()
	if len(value) != len(names) {
		t.Fatalf("key set = %v, want exactly %v", keysOf(value), names)
	}
	for _, name := range names {
		if _, ok := value[name]; !ok {
			t.Errorf("key set %v is missing %q", keysOf(value), name)
		}
	}
}

func keysOf(value map[string]any) []string {
	keys := make([]string, 0, len(value))
	for key := range value {
		keys = append(keys, key)
	}
	return keys
}

func TestFCMDataOnlyContractAndOAuth(t *testing.T) {
	var oauthCalls, sendCalls atomic.Int32
	var gotToken string
	var gotData map[string]any
	sender, _, _ := testFCMSender(t, func(key *rsa.PrivateKey, audience *string) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/oauth" {
				oauthCalls.Add(1)
				serveOAuth(w, r, key, *audience)
				return
			}
			sendCalls.Add(1)
			if r.Method != http.MethodPost || r.URL.Path != "/v1/projects/"+testFCMProject+"/messages:send" {
				t.Errorf("FCM request = %s %s", r.Method, r.URL.Path)
			}
			if r.Header.Get("Authorization") != "Bearer fake-fcm-access" {
				t.Errorf("Authorization header = %q", r.Header.Get("Authorization"))
			}
			if r.Header.Get("Content-Type") != "application/json; charset=utf-8" {
				t.Errorf("Content-Type = %q", r.Header.Get("Content-Type"))
			}
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("decode FCM request: %v", err)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			checkExactStringKeys(t, body, "message")
			message, ok := body["message"].(map[string]any)
			if !ok {
				t.Errorf("message has type %T", body["message"])
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			checkExactStringKeys(t, message, "token", "data")
			gotToken, _ = message["token"].(string)
			gotData, _ = message["data"].(map[string]any)
			checkExactStringKeys(t, gotData, "uid", "kind", "severity", "title", "body")
			w.WriteHeader(http.StatusOK)
		})
	})
	if err := sender.Send(context.Background(), "fcm-device-token", testPayload()); err != nil {
		t.Fatalf("first FCM Send: %v", err)
	}
	if err := sender.Send(context.Background(), "fcm-device-token", testPayload()); err != nil {
		t.Fatalf("second FCM Send: %v", err)
	}
	if oauthCalls.Load() != 1 || sendCalls.Load() != 2 {
		t.Fatalf("OAuth/send requests = %d/%d, want 1/2", oauthCalls.Load(), sendCalls.Load())
	}
	if gotToken != "fcm-device-token" {
		t.Fatalf("FCM routing token = %q", gotToken)
	}
	want := testPayload()
	for key, value := range map[string]string{
		"uid": want.UID, "kind": want.Kind, "severity": want.Severity,
		"title": want.Title, "body": want.Body,
	} {
		if gotData[key] != value {
			t.Errorf("FCM data[%q] = %v, want %q", key, gotData[key], value)
		}
	}
}

func TestFCMFailureClassificationAndNoInternalRetry(t *testing.T) {
	for _, tc := range []struct {
		name       string
		statusCode int
		body       string
		kind       FailureKind
	}{
		{"unregistered", http.StatusNotFound, `{"error":{"status":"NOT_FOUND","details":[{"@type":"type.googleapis.com/google.firebase.fcm.v1.FcmError","errorCode":"UNREGISTERED"}]}}`, FailureUnregistered},
		{"resource not found without device code", http.StatusNotFound, `{"error":{"status":"NOT_FOUND"}}`, FailurePermanent},
		{"invalid argument", http.StatusBadRequest, `{"error":{"status":"INVALID_ARGUMENT","message":"private-key-marker fcm-device-marker"}}`, FailurePermanent},
		{"request timeout", http.StatusRequestTimeout, `{"error":{"message":"temporary timeout"}}`, FailureTransient},
		{"rate limited", http.StatusTooManyRequests, `{"error":{"message":"temporary rate limit"}}`, FailureTransient},
		{"temporary server failure", http.StatusServiceUnavailable, `{"error":{"message":"private-key-marker fcm-device-marker"}}`, FailureTransient},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var sendCalls atomic.Int32
			sender, _, _ := testFCMSender(t, func(key *rsa.PrivateKey, audience *string) http.Handler {
				return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if r.URL.Path == "/oauth" {
						serveOAuth(w, r, key, *audience)
						return
					}
					sendCalls.Add(1)
					w.WriteHeader(tc.statusCode)
					_, _ = io.WriteString(w, tc.body)
				})
			})
			err := sender.Send(context.Background(), "fcm-device-marker", testPayload())
			if err == nil {
				t.Fatal("Send unexpectedly succeeded")
			}
			var failure *Failure
			if !errors.As(err, &failure) || failure.Kind != tc.kind {
				t.Fatalf("error = %#v, want Failure kind %s", err, tc.kind)
			}
			if sendCalls.Load() != 1 {
				t.Fatalf("provider requests = %d, want one attempt", sendCalls.Load())
			}
			if strings.Contains(err.Error(), "private-key-marker") || strings.Contains(err.Error(), "fcm-device-marker") {
				t.Fatalf("provider error leaked credential/device data: %v", err)
			}
		})
	}
}

func testAPNsKey(t *testing.T) (string, *ecdsa.PrivateKey) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate APNs key: %v", err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatalf("encode APNs key: %v", err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})), key
}

func verifyES256JWT(t *testing.T, raw string, key *ecdsa.PrivateKey) map[string]any {
	t.Helper()
	parts := strings.Split(raw, ".")
	if len(parts) != 3 {
		t.Fatalf("APNs bearer token has %d JWT segments", len(parts))
	}
	var header map[string]any
	decoded, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil || json.Unmarshal(decoded, &header) != nil {
		t.Fatalf("decode APNs JWT header: %v", err)
	}
	if header["alg"] != "ES256" || header["kid"] != testAPNSKeyID {
		t.Fatalf("APNs JWT header = %v", header)
	}
	claimsBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		t.Fatalf("decode APNs JWT claims: %v", err)
	}
	var claims map[string]any
	if err := json.Unmarshal(claimsBytes, &claims); err != nil {
		t.Fatalf("parse APNs JWT claims: %v", err)
	}
	signature, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil || len(signature) != 64 {
		t.Fatalf("APNs JWT signature size = %d, err=%v", len(signature), err)
	}
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if !ecdsa.Verify(&key.PublicKey, digest[:], new(big.Int).SetBytes(signature[:32]), new(big.Int).SetBytes(signature[32:])) {
		t.Fatal("APNs JWT signature did not verify")
	}
	return claims
}

func TestAPNsDataOnlyContractAndHeaders(t *testing.T) {
	privateKey, key := testAPNsKey(t)
	var serverURL string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/3/device/apns-device-token" {
			t.Errorf("APNs request = %s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("apns-topic") != testAPNSTopic || r.Header.Get("apns-push-type") != "background" || r.Header.Get("apns-priority") != "5" {
			t.Errorf("APNs headers: topic=%q type=%q priority=%q", r.Header.Get("apns-topic"), r.Header.Get("apns-push-type"), r.Header.Get("apns-priority"))
		}
		if !strings.HasPrefix(r.Header.Get("Authorization"), "bearer ") {
			t.Errorf("APNs authorization header missing bearer token")
		} else {
			claims := verifyES256JWT(t, strings.TrimPrefix(r.Header.Get("Authorization"), "bearer "), key)
			if claims["iss"] != testAPNSTeam {
				t.Errorf("APNs JWT issuer = %v", claims["iss"])
			}
			if claims["aud"] != nil {
				t.Errorf("APNs JWT must not add an aud claim: %v", claims["aud"])
			}
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode APNs body: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		checkExactStringKeys(t, body, "aps", "uid", "kind", "severity", "title", "body")
		aps, ok := body["aps"].(map[string]any)
		if !ok || len(aps) != 1 || aps["content-available"] != float64(1) {
			t.Errorf("APNs aps = %v, want only content-available=1", body["aps"])
		}
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(srv.Close)
	serverURL = srv.URL
	sender, err := New(Config{
		Provider: ProviderAPNs, APNSTeamID: testAPNSTeam, APNSKeyID: testAPNSKeyID,
		APNSBundleID: testAPNSTopic, APNSPrivateKey: privateKey, apnsEndpoint: serverURL,
	})
	if err != nil {
		t.Fatalf("New APNs sender: %v", err)
	}
	if err := sender.Send(context.Background(), "apns-device-token", testPayload()); err != nil {
		t.Fatalf("APNs Send: %v", err)
	}
}

func TestAPNsFailureClassificationSanitizesDeviceToken(t *testing.T) {
	privateKey, _ := testAPNsKey(t)
	for _, tc := range []struct {
		name       string
		statusCode int
		body       string
		kind       FailureKind
	}{
		{"410 unregistered", http.StatusGone, `{"reason":"Unregistered","timestamp":123}`, FailureUnregistered},
		{"unregistered reason", http.StatusBadRequest, `{"reason":"Unregistered"}`, FailureUnregistered},
		{"bad device token is not evidence of retirement", http.StatusBadRequest, `{"reason":"BadDeviceToken"}`, FailurePermanent},
		{"invalid provider token", http.StatusForbidden, `{"reason":"InvalidProviderToken"}`, FailurePermanent},
		{"temporary server failure", http.StatusServiceUnavailable, `{"reason":"InternalServerError"}`, FailureTransient},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tc.statusCode)
				_, _ = io.WriteString(w, tc.body)
			}))
			t.Cleanup(srv.Close)
			sender, err := New(Config{
				Provider: ProviderAPNs, APNSTeamID: testAPNSTeam, APNSKeyID: testAPNSKeyID,
				APNSBundleID: testAPNSTopic, APNSPrivateKey: privateKey, apnsEndpoint: srv.URL,
			})
			if err != nil {
				t.Fatalf("New APNs sender: %v", err)
			}
			err = sender.Send(context.Background(), "apns-secret-device-token", testPayload())
			if err == nil {
				t.Fatal("Send unexpectedly succeeded")
			}
			var failure *Failure
			if !errors.As(err, &failure) || failure.Kind != tc.kind {
				t.Fatalf("error = %#v, want Failure kind %s", err, tc.kind)
			}
			if strings.Contains(err.Error(), "apns-secret-device-token") || strings.Contains(err.Error(), "InvalidProviderToken\"") {
				t.Fatalf("APNs failure leaked remote detail or device token: %v", err)
			}
		})
	}
}

func TestProviderConfigRefusesPartialCredentials(t *testing.T) {
	if _, err := New(Config{Provider: ProviderFCM, ServiceAccountJSON: "{}"}); err == nil {
		t.Fatal("FCM accepted empty service-account material")
	}
	if _, err := New(Config{Provider: ProviderAPNs, APNSTeamID: testAPNSTeam, APNSKeyID: testAPNSKeyID, APNSBundleID: testAPNSTopic}); err == nil {
		t.Fatal("APNs accepted missing private key")
	}
	if _, err := New(Config{Provider: Provider("future")}); err == nil {
		t.Fatal("unknown provider must be refused")
	}
	if _, err := New(Config{Provider: ProviderAPNs, APNSTeamID: testAPNSTeam, APNSKeyID: testAPNSKeyID, APNSBundleID: testAPNSTopic, APNSPrivateKey: "private-key-marker"}); err == nil {
		t.Fatal("APNs accepted a non-PEM secret")
	} else if strings.Contains(err.Error(), "private-key-marker") {
		t.Fatalf("configuration error leaked private key: %v", err)
	}
}

func TestSensitiveContentRefusalIsTypedAndPreflight(t *testing.T) {
	var calls atomic.Int32
	privateKey, _ := testAPNsKey(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(srv.Close)
	sender, err := New(Config{
		Provider: ProviderAPNs, APNSTeamID: testAPNSTeam, APNSKeyID: testAPNSKeyID,
		APNSBundleID: testAPNSTopic, APNSPrivateKey: privateKey, apnsEndpoint: srv.URL,
	})
	if err != nil {
		t.Fatalf("New APNs sender: %v", err)
	}
	for _, text := range []string{"/data/private/tax.pdf", "naslo_session=secret", "tok:docs/report.pdf:9"} {
		pl := testPayload()
		pl.Body = text
		err := sender.Send(context.Background(), "device-token", pl)
		if err == nil || !errs.Is(err, errs.CodeSchemaInvalid) || !IsPermanent(err) {
			t.Errorf("Send(%q) error = %v, want permanent typed SCHEMA_INVALID", text, err)
		}
	}
	if calls.Load() != 0 {
		t.Fatalf("provider calls = %d, want 0 for refused content", calls.Load())
	}
}

func TestFCMTokenExchangeRejectsRedirectAndBoundsResponse(t *testing.T) {
	account, _ := testFCMAccount(t)
	shadowCalls := atomic.Int32{}
	shadow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		shadowCalls.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer shadow.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/oauth" {
			http.Redirect(w, r, shadow.URL, http.StatusFound)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(srv.Close)
	sender, err := New(Config{Provider: ProviderFCM, ServiceAccountJSON: account,
		oauthEndpoint: srv.URL + "/oauth", fcmEndpoint: srv.URL + "/send"})
	if err != nil {
		t.Fatalf("New FCM sender: %v", err)
	}
	err = sender.Send(context.Background(), "device-token", testPayload())
	if err == nil || !IsPermanent(err) {
		t.Fatalf("redirected OAuth exchange error = %v, want terminal failure", err)
	}
	if shadowCalls.Load() != 0 {
		t.Fatalf("redirect destination calls = %d, want zero", shadowCalls.Load())
	}
}

func TestAPNsURLValidationAndTimeout(t *testing.T) {
	privateKey, _ := testAPNsKey(t)
	for _, endpoint := range []string{"ftp://push.invalid", "https:///bad", "https://key:secret@push.invalid"} {
		if _, err := New(Config{Provider: ProviderAPNs, APNSTeamID: testAPNSTeam, APNSKeyID: testAPNSKeyID,
			APNSBundleID: testAPNSTopic, APNSPrivateKey: privateKey, apnsEndpoint: endpoint}); err == nil {
			t.Errorf("endpoint %q was accepted", endpoint)
		}
	}
	if _, err := New(Config{Provider: ProviderAPNs, APNSTeamID: testAPNSTeam, APNSKeyID: testAPNSKeyID,
		APNSBundleID: testAPNSTopic, APNSPrivateKey: privateKey, Timeout: -time.Second}); err == nil {
		t.Fatal("negative timeout must be refused")
	}
}
