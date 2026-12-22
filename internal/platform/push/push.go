package push

// NAS 侧推送出口:FCM HTTP v1 或 APNs。每次 Send 只做一次平台请求；
// 网络/5xx 交给 notify worker 的有界退避,设备失效与配置/载荷拒绝为
// typed 确定性失败。平台凭据只在进程内存中,不属于通知或设备行。

import (
	"bytes"
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"naslo/internal/errs"
)

const (
	// DefaultTimeout 是一次设备投递的 HTTP 时限,小于 notify 的发送租约。
	DefaultTimeout = 10 * time.Second

	maxPayloadBytes = 4096
	maxTokenLen     = 512
	maxCredential   = 64 << 10
	maxResponseBody = 64 << 10

	fcmScope          = "https://www.googleapis.com/auth/firebase.messaging"
	oauthTokenURL     = "https://oauth2.googleapis.com/token"
	fcmSendURL        = "https://fcm.googleapis.com/v1/projects/"
	apnsProductionURL = "https://api.push.apple.com"
	apnsSandboxURL    = "https://api.sandbox.push.apple.com"
	providerTokenTTL  = 50 * time.Minute
)

// Provider 是一个 NAS 实例使用的推送出口。设备登记表没有平台字段,
// 因而同一实例只配置一个 provider;应用可通过 FCM 覆盖 Android/iOS,
// 或在只登记原生 Apple token 的部署选择 APNs。
type Provider string

const (
	ProviderFCM  Provider = "fcm"
	ProviderAPNs Provider = "apns"
)

// FailureKind 区分 worker 可以退避重试的瞬态错误与确定性拒绝。
type FailureKind string

const (
	FailureTransient    FailureKind = "transient"
	FailurePermanent    FailureKind = "permanent"
	FailureUnregistered FailureKind = "unregistered-device"
)

// Failure 是经脱敏的 provider 结果。错误文本只包含 provider、HTTP 状态
// 和固定原因词,永远不包含请求体、设备 token、OAuth assertion 或私钥。
type Failure struct {
	Kind       FailureKind
	Provider   Provider
	StatusCode int
	reason     string
	cause      error
}

func (f *Failure) Error() string {
	if f == nil {
		return "push: failure"
	}
	var b strings.Builder
	b.WriteString("push: ")
	b.WriteString(string(f.Provider))
	if f.StatusCode != 0 {
		fmt.Fprintf(&b, " returned HTTP %d", f.StatusCode)
	}
	if f.reason != "" {
		b.WriteString(": ")
		b.WriteString(f.reason)
	}
	return b.String()
}

func (f *Failure) Unwrap() error { return f.cause }

// Permanent reports that another automatic send cannot repair this failure.
func (f *Failure) Permanent() bool { return f != nil && f.Kind != FailureTransient }

// IsPermanent 用于组合根把 provider 确定性错误送入 notify 的终态分支。
func IsPermanent(err error) bool {
	var failure *Failure
	return errors.As(err, &failure) && failure.Permanent()
}

// IsUnregistered 标记可安全移除对应设备关联的 provider 结果。
func IsUnregistered(err error) bool {
	var failure *Failure
	return errors.As(err, &failure) && failure.Kind == FailureUnregistered
}

// Config 是 nasd 组合根传入的推送配置。ServiceAccountJSON 与
// APNsPrivateKey 只从显式环境变量读取,不从 flags、数据库或通知读取。
// 未导出的 endpoint 字段仅供同包 fake-server 测试替换固定平台 URL。
type Config struct {
	Provider Provider

	// FCM service-account JSON 是 NAS 配置秘密;其中包含 project_id、
	// client_email 与 RSA private_key。JSON 永不写库或进入错误文本。
	ServiceAccountJSON string

	// APNs 凭据按 Apple key/team/topic 配置。APNsPrivateKey 是 .p8 PEM。
	APNSTeamID     string
	APNSKeyID      string
	APNSBundleID   string
	APNSPrivateKey string
	APNSSandbox    bool

	Timeout time.Duration
	Client  *http.Client

	oauthEndpoint string
	fcmEndpoint   string
	apnsEndpoint  string
}

type fcmAccount struct {
	Type        string `json:"type"`
	ProjectID   string `json:"project_id"`
	ClientEmail string `json:"client_email"`
	PrivateKey  string `json:"private_key"`
}

type apnsCredentials struct {
	teamID   string
	keyID    string
	topic    string
	key      *ecdsa.PrivateKey
	sandbox  bool
	endpoint string
}

// Sender 是一个可并发复用的 FCM 或 APNs 出站适配器。
type Sender struct {
	provider Provider
	client   *http.Client
	timeout  time.Duration

	projectID string
	fcmEmail  string
	fcmKey    *rsa.PrivateKey
	oauthURL  string
	fcmURL    string

	apns apnsCredentials

	tokenMu      sync.Mutex
	accessToken  string
	accessExpiry time.Time
	providerJWT  string
	providerExp  time.Time
}

// Payload 是平台 data-only 内容契约,线上只能有这五个键。
// 设备 token 和 NAS 侧幂等信息分别位于 HTTP 路由/worker,不属于应用载荷。
type Payload struct {
	UID      string `json:"uid"`
	Kind     string `json:"kind"`
	Severity string `json:"severity"`
	Title    string `json:"title"`
	Body     string `json:"body"`
}

// New 检查 provider 与完整凭据,缺失或不完整即启动失败,不会注册一个
// 看似存在但发不出的 push 渠道。
func New(cfg Config) (*Sender, error) {
	if cfg.Timeout < 0 {
		return nil, errs.E(errs.CodeSchemaInvalid, "push: timeout must not be negative")
	}
	if cfg.Timeout == 0 {
		cfg.Timeout = DefaultTimeout
	}
	client := cfg.Client
	if client == nil {
		client = &http.Client{}
	}
	clientCopy := *client
	clientCopy.Timeout = cfg.Timeout
	clientCopy.CheckRedirect = func(_ *http.Request, _ []*http.Request) error {
		return http.ErrUseLastResponse
	}
	s := &Sender{provider: cfg.Provider, client: &clientCopy, timeout: cfg.Timeout}
	switch cfg.Provider {
	case ProviderFCM:
		account, key, err := parseFCMAccount(cfg.ServiceAccountJSON)
		if err != nil {
			return nil, err
		}
		s.projectID, s.fcmEmail, s.fcmKey = account.ProjectID, account.ClientEmail, key
		s.oauthURL = cfg.oauthEndpoint
		if s.oauthURL == "" {
			s.oauthURL = oauthTokenURL
		}
		s.fcmURL = cfg.fcmEndpoint
		if s.fcmURL == "" {
			s.fcmURL = fcmSendURL + url.PathEscape(account.ProjectID) + "/messages:send"
		}
		if err := validateProviderURL(s.oauthURL); err != nil {
			return nil, errs.E(errs.CodeSchemaInvalid, "push: FCM OAuth endpoint is invalid")
		}
		if err := validateProviderURL(s.fcmURL); err != nil {
			return nil, errs.E(errs.CodeSchemaInvalid, "push: FCM endpoint is invalid")
		}
	case ProviderAPNs:
		key, err := parseAPNsPrivateKey(cfg.APNSPrivateKey)
		if err != nil {
			return nil, errs.E(errs.CodeSchemaInvalid, "push: APNs private key is invalid")
		}
		if !safeIdentifier(cfg.APNSTeamID) || !safeIdentifier(cfg.APNSKeyID) || !safeTopic(cfg.APNSBundleID) {
			return nil, errs.E(errs.CodeSchemaInvalid,
				"push: APNs team id, key id and bundle id are required and must be single-line")
		}
		endpoint := cfg.apnsEndpoint
		if endpoint == "" {
			endpoint = apnsProductionURL
			if cfg.APNSSandbox {
				endpoint = apnsSandboxURL
			}
		}
		if err := validateProviderURL(endpoint); err != nil {
			return nil, errs.E(errs.CodeSchemaInvalid, "push: APNs endpoint is invalid")
		}
		s.apns = apnsCredentials{
			teamID: cfg.APNSTeamID, keyID: cfg.APNSKeyID, topic: cfg.APNSBundleID,
			key: key, sandbox: cfg.APNSSandbox, endpoint: strings.TrimRight(endpoint, "/"),
		}
	default:
		return nil, errs.E(errs.CodeSchemaInvalid, "push: provider must be fcm or apns")
	}
	return s, nil
}

// Send performs one provider request. Transient network/5xx/429 failures are
// returned for the notify worker's bounded exponential backoff; no retry is
// performed inside this adapter.
func (s *Sender) Send(ctx context.Context, deviceToken string, pl Payload) error {
	if err := validatePayload(deviceToken, pl); err != nil {
		return &Failure{Kind: FailurePermanent, Provider: s.provider,
			reason: "invalid data-only payload", cause: err}
	}
	switch s.provider {
	case ProviderFCM:
		return s.sendFCM(ctx, deviceToken, pl)
	case ProviderAPNs:
		return s.sendAPNs(ctx, deviceToken, pl)
	default:
		return &Failure{Kind: FailurePermanent, Provider: s.provider, reason: "provider is not configured"}
	}
}

func (s *Sender) sendFCM(ctx context.Context, token string, pl Payload) error {
	access, err := s.fcmAccessToken(ctx)
	if err != nil {
		return err
	}
	body, err := json.Marshal(fcmRequest{Message: fcmMessage{Token: token, Data: pl}})
	if err != nil {
		return &Failure{Kind: FailurePermanent, Provider: ProviderFCM, reason: "could not encode payload"}
	}
	if len(body) > maxPayloadBytes {
		return &Failure{Kind: FailurePermanent, Provider: ProviderFCM, reason: "data-only payload exceeds 4096 bytes",
			cause: errs.E(errs.CodeSchemaInvalid, "push: data-only payload exceeds 4096 bytes")}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.fcmURL, bytes.NewReader(body))
	if err != nil {
		return &Failure{Kind: FailurePermanent, Provider: ProviderFCM, reason: "could not build request"}
	}
	req.Header.Set("Authorization", "Bearer "+access)
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	resp, err := s.client.Do(req)
	if err != nil {
		return &Failure{Kind: FailureTransient, Provider: ProviderFCM, reason: "transport failure"}
	}
	defer resp.Body.Close()
	response, readErr := readResponse(resp.Body)
	if readErr != nil {
		return &Failure{Kind: FailureTransient, Provider: ProviderFCM, reason: "response read failure"}
	}
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return nil
	}
	return classifyFCMFailure(resp.StatusCode, response)
}

type fcmRequest struct {
	Message fcmMessage `json:"message"`
}

type fcmMessage struct {
	Token string  `json:"token"`
	Data  Payload `json:"data"`
}

type fcmErrorResponse struct {
	Error struct {
		Status  string `json:"status"`
		Details []struct {
			Type      string `json:"@type"`
			ErrorCode string `json:"errorCode"`
		} `json:"details"`
	} `json:"error"`
}

func classifyFCMFailure(statusCode int, body []byte) error {
	var decoded fcmErrorResponse
	_ = json.Unmarshal(body, &decoded)
	for _, detail := range decoded.Error.Details {
		if detail.ErrorCode == "UNREGISTERED" {
			return &Failure{Kind: FailureUnregistered, Provider: ProviderFCM, StatusCode: statusCode,
				reason: "device is unregistered"}
		}
	}
	if statusCode == http.StatusRequestTimeout || statusCode == http.StatusTooManyRequests || statusCode >= 500 {
		return &Failure{Kind: FailureTransient, Provider: ProviderFCM, StatusCode: statusCode,
			reason: "provider is temporarily unavailable"}
	}
	reason := "provider rejected the request"
	switch decoded.Error.Status {
	case "INVALID_ARGUMENT":
		reason = "provider rejected the request (INVALID_ARGUMENT)"
	case "UNAUTHENTICATED", "PERMISSION_DENIED":
		reason = "provider credentials or project configuration were rejected"
	}
	return &Failure{Kind: FailurePermanent, Provider: ProviderFCM, StatusCode: statusCode, reason: reason}
}

type serviceAccountTokenResponse struct {
	AccessToken string `json:"access_token"`
	TokenType   string `json:"token_type"`
	ExpiresIn   int64  `json:"expires_in"`
}

func (s *Sender) fcmAccessToken(ctx context.Context) (string, error) {
	s.tokenMu.Lock()
	defer s.tokenMu.Unlock()
	if s.accessToken != "" && time.Until(s.accessExpiry) > time.Minute {
		return s.accessToken, nil
	}
	assertion, err := s.serviceAccountAssertion(time.Now())
	if err != nil {
		return "", &Failure{Kind: FailurePermanent, Provider: ProviderFCM, reason: "could not sign service-account assertion"}
	}
	form := url.Values{
		"grant_type": {"urn:ietf:params:oauth:grant-type:jwt-bearer"},
		"assertion":  {assertion},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.oauthURL, strings.NewReader(form.Encode()))
	if err != nil {
		return "", &Failure{Kind: FailurePermanent, Provider: ProviderFCM, reason: "could not build OAuth request"}
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := s.client.Do(req)
	if err != nil {
		return "", &Failure{Kind: FailureTransient, Provider: ProviderFCM, reason: "OAuth transport failure"}
	}
	defer resp.Body.Close()
	body, readErr := readResponse(resp.Body)
	if readErr != nil {
		return "", &Failure{Kind: FailureTransient, Provider: ProviderFCM, reason: "OAuth response read failure"}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		kind, reason := FailurePermanent, "OAuth credentials were rejected"
		if resp.StatusCode == http.StatusRequestTimeout || resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
			kind, reason = FailureTransient, "OAuth service is temporarily unavailable"
		}
		return "", &Failure{Kind: kind, Provider: ProviderFCM, StatusCode: resp.StatusCode, reason: reason}
	}
	var token serviceAccountTokenResponse
	if err := json.Unmarshal(body, &token); err != nil || token.AccessToken == "" {
		return "", &Failure{Kind: FailurePermanent, Provider: ProviderFCM, reason: "OAuth response was invalid"}
	}
	lifetime := time.Duration(token.ExpiresIn) * time.Second
	if lifetime <= 0 || lifetime > time.Hour {
		lifetime = time.Hour
	}
	s.accessToken = token.AccessToken
	s.accessExpiry = time.Now().Add(lifetime)
	return s.accessToken, nil
}

func (s *Sender) serviceAccountAssertion(now time.Time) (string, error) {
	header, err := json.Marshal(map[string]string{"alg": "RS256", "typ": "JWT"})
	if err != nil {
		return "", err
	}
	claims, err := json.Marshal(map[string]any{
		"iss":   s.fcmEmail,
		"scope": fcmScope,
		"aud":   s.oauthURL,
		"iat":   now.Unix(),
		"exp":   now.Add(time.Hour).Unix(),
	})
	if err != nil {
		return "", err
	}
	unsigned := rawURL(header) + "." + rawURL(claims)
	digest := sha256.Sum256([]byte(unsigned))
	signature, err := rsa.SignPKCS1v15(rand.Reader, s.fcmKey, crypto.SHA256, digest[:])
	if err != nil {
		return "", err
	}
	return unsigned + "." + rawURL(signature), nil
}

func (s *Sender) sendAPNs(ctx context.Context, token string, pl Payload) error {
	providerJWT, err := s.apnsProviderToken(time.Now())
	if err != nil {
		return &Failure{Kind: FailurePermanent, Provider: ProviderAPNs, reason: "could not sign provider token"}
	}
	body, err := json.Marshal(apnsRequest{
		APS:     apnsAPS{ContentAvailable: 1},
		Payload: pl,
	})
	if err != nil {
		return &Failure{Kind: FailurePermanent, Provider: ProviderAPNs, reason: "could not encode payload"}
	}
	if len(body) > maxPayloadBytes {
		return &Failure{Kind: FailurePermanent, Provider: ProviderAPNs, reason: "data-only payload exceeds 4096 bytes",
			cause: errs.E(errs.CodeSchemaInvalid, "push: data-only payload exceeds 4096 bytes")}
	}
	endpoint := s.apns.endpoint + "/3/device/" + url.PathEscape(token)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return &Failure{Kind: FailurePermanent, Provider: ProviderAPNs, reason: "could not build request"}
	}
	req.Header.Set("Authorization", "bearer "+providerJWT)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("apns-topic", s.apns.topic)
	req.Header.Set("apns-push-type", "background")
	req.Header.Set("apns-priority", "5")
	resp, err := s.client.Do(req)
	if err != nil {
		// APNs URL 包含设备 token;不把标准库错误原文带入 last_error。
		return &Failure{Kind: FailureTransient, Provider: ProviderAPNs, reason: "transport failure"}
	}
	defer resp.Body.Close()
	response, readErr := readResponse(resp.Body)
	if readErr != nil {
		return &Failure{Kind: FailureTransient, Provider: ProviderAPNs, reason: "response read failure"}
	}
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return nil
	}
	return classifyAPNsFailure(resp.StatusCode, response)
}

type apnsAPS struct {
	ContentAvailable int `json:"content-available"`
}

type apnsRequest struct {
	APS apnsAPS `json:"aps"`
	Payload
}

type apnsErrorResponse struct {
	Reason string `json:"reason"`
}

func classifyAPNsFailure(statusCode int, body []byte) error {
	var decoded apnsErrorResponse
	_ = json.Unmarshal(body, &decoded)
	// BadDeviceToken 不含「令牌退役」语义:Apple 文档将其与 sandbox/production 环境
	// 或 topic 配错关联,环境配错时每次投递都会返回该 reason,按未注册删行会把
	// 配置错误放大为静默清除全部推送登记。只有 410/Unregistered 才是明确的令牌退役。
	if statusCode == http.StatusGone || decoded.Reason == "Unregistered" {
		return &Failure{Kind: FailureUnregistered, Provider: ProviderAPNs, StatusCode: statusCode,
			reason: "device is unregistered"}
	}
	if statusCode == http.StatusTooManyRequests || statusCode == http.StatusRequestTimeout || statusCode >= 500 {
		return &Failure{Kind: FailureTransient, Provider: ProviderAPNs, StatusCode: statusCode,
			reason: "provider is temporarily unavailable"}
	}
	reason := "provider rejected the request"
	switch decoded.Reason {
	case "BadDeviceToken":
		reason = "device token was rejected"
	case "InvalidProviderToken", "ExpiredProviderToken", "MissingProviderToken":
		reason = "provider credentials were rejected"
	case "PayloadTooLarge":
		reason = "provider rejected the request (payload too large)"
	case "DeviceTokenNotForTopic":
		reason = "device token does not match the configured topic"
	}
	return &Failure{Kind: FailurePermanent, Provider: ProviderAPNs, StatusCode: statusCode, reason: reason}
}

func (s *Sender) apnsProviderToken(now time.Time) (string, error) {
	s.tokenMu.Lock()
	defer s.tokenMu.Unlock()
	if s.providerJWT != "" && time.Until(s.providerExp) > time.Minute {
		return s.providerJWT, nil
	}
	header, err := json.Marshal(map[string]string{"alg": "ES256", "kid": s.apns.keyID})
	if err != nil {
		return "", err
	}
	claims, err := json.Marshal(map[string]any{"iss": s.apns.teamID, "iat": now.Unix()})
	if err != nil {
		return "", err
	}
	unsigned := rawURL(header) + "." + rawURL(claims)
	digest := sha256.Sum256([]byte(unsigned))
	r, ss, err := ecdsa.Sign(rand.Reader, s.apns.key, digest[:])
	if err != nil {
		return "", err
	}
	signature := make([]byte, 64)
	r.FillBytes(signature[:32])
	ss.FillBytes(signature[32:])
	s.providerJWT = unsigned + "." + rawURL(signature)
	s.providerExp = now.Add(providerTokenTTL)
	return s.providerJWT, nil
}

func parseFCMAccount(raw string) (fcmAccount, *rsa.PrivateKey, error) {
	if raw == "" || len(raw) > maxCredential {
		return fcmAccount{}, nil, errs.E(errs.CodeSchemaInvalid, "push: FCM service-account JSON is required and must be at most 64 KiB")
	}
	var account fcmAccount
	if err := json.Unmarshal([]byte(raw), &account); err != nil {
		return fcmAccount{}, nil, errs.E(errs.CodeSchemaInvalid, "push: FCM service-account JSON is invalid")
	}
	if account.Type != "service_account" || !safeEmail(account.ClientEmail) || !validProjectID(account.ProjectID) {
		return fcmAccount{}, nil, errs.E(errs.CodeSchemaInvalid,
			"push: FCM service-account JSON requires a service account, client email and project id")
	}
	block, _ := pem.Decode([]byte(account.PrivateKey))
	if block == nil {
		return fcmAccount{}, nil, errs.E(errs.CodeSchemaInvalid, "push: FCM service-account private key is invalid")
	}
	var key *rsa.PrivateKey
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err == nil {
		key, _ = parsed.(*rsa.PrivateKey)
	}
	if key == nil {
		key, err = x509.ParsePKCS1PrivateKey(block.Bytes)
	}
	if err != nil || key == nil {
		return fcmAccount{}, nil, errs.E(errs.CodeSchemaInvalid, "push: FCM service-account private key is invalid")
	}
	if err := key.Validate(); err != nil {
		return fcmAccount{}, nil, errs.E(errs.CodeSchemaInvalid, "push: FCM service-account private key is invalid")
	}
	return account, key, nil
}

func parseAPNsPrivateKey(raw string) (*ecdsa.PrivateKey, error) {
	if raw == "" || len(raw) > maxCredential {
		return nil, errors.New("APNs private key is absent or too large")
	}
	block, _ := pem.Decode([]byte(raw))
	if block == nil {
		return nil, errors.New("APNs private key is not PEM")
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, err
	}
	key, ok := parsed.(*ecdsa.PrivateKey)
	if !ok || key.Curve.Params().Name != "P-256" {
		return nil, errors.New("APNs private key must be ECDSA P-256")
	}
	return key, nil
}

func validatePayload(token string, pl Payload) error {
	if token == "" || len(token) > maxTokenLen || strings.ContainsAny(token, "\r\n") {
		return errs.E(errs.CodeSchemaInvalid, "push: device token must be 1..512 bytes and single-line")
	}
	for name, value := range map[string]string{
		"uid": pl.UID, "kind": pl.Kind, "severity": pl.Severity, "title": pl.Title,
	} {
		if value == "" || strings.ContainsAny(value, "\r\n\x00") {
			return errs.E(errs.CodeSchemaInvalid, "push: "+name+" must be non-empty and single-line")
		}
	}
	if strings.ContainsRune(pl.Body, '\x00') {
		return errs.E(errs.CodeSchemaInvalid, "push: body contains a NUL byte")
	}
	for _, field := range []struct{ name, text string }{{"title", pl.Title}, {"body", pl.Body}} {
		if class, hit := inspectContent(field.text); hit {
			return errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("push: %s refused (%s) - sensitive content never enters the push payload", field.name, class))
		}
	}
	return nil
}

func readResponse(r io.Reader) ([]byte, error) {
	body, err := io.ReadAll(io.LimitReader(r, maxResponseBody+1))
	if err != nil {
		return nil, err
	}
	if len(body) > maxResponseBody {
		return nil, errors.New("provider response exceeds bounded read limit")
	}
	return body, nil
}

func validateProviderURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return errors.New("invalid provider URL")
	}
	return nil
}

func rawURL(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

func safeIdentifier(s string) bool {
	return s != "" && len(s) <= 128 && !strings.ContainsAny(s, "\r\n\x00")
}

func safeTopic(s string) bool {
	if !safeIdentifier(s) || strings.ContainsAny(s, " /\\") {
		return false
	}
	return true
}

func safeEmail(s string) bool {
	return safeIdentifier(s) && strings.Contains(s, "@")
}

var projectIDPattern = regexp.MustCompile(`^[a-z][a-z0-9-]{4,62}[a-z0-9]$`)

func validProjectID(s string) bool { return projectIDPattern.MatchString(s) }

// 内容卫生清单以 mobile/lib/src/push/push_content_policy.dart 为唯一事实
// 源;本包镜像同一组 RE2 判定,由 content_test.go 与客户端向量逐项钉测。
type sensitiveClass string

const (
	sensitiveCredential  sensitiveClass = "credential-material"
	sensitiveObservation sensitiveClass = "observation-token"
	sensitiveFilePath    sensitiveClass = "file-path"
)

var sensitiveContentRules = []struct {
	class sensitiveClass
	re    *regexp.Regexp
}{
	{sensitiveCredential, regexp.MustCompile(`(?i)naslo_session`)},
	{sensitiveCredential, regexp.MustCompile(`(?i)naslo_csrf`)},
	{sensitiveCredential, regexp.MustCompile(`(?i)authorization\s*:`)},
	{sensitiveCredential, regexp.MustCompile(`(?i)set-cookie\s*:`)},
	{sensitiveCredential, regexp.MustCompile(`(?i)\bcookie\s*:`)},
	{sensitiveCredential, regexp.MustCompile(`(?i)\bbearer\s+[A-Za-z0-9._~+/=-]+`)},
	{sensitiveObservation, regexp.MustCompile(`\btok:[^:\s]+:\d+\b`)},
	{sensitiveFilePath, regexp.MustCompile(`(?i)\.(jpg|jpeg|png|gif|webp|bmp|heic|heif|tif|tiff|pdf|docx?|xlsx?|pptx?` +
		`|odt|ods|odp|zip|7z|rar|tar|gz|tgz|bz2|xz|zst|mp3|flac|ogg|wav|m4a` +
		`|mp4|mkv|avi|mov|webm|iso|img|dmg|apk|deb|rpm|sqlite3?|db|log|ya?ml` +
		`|json|xml|csv|md|txt|bak|conf)(?:[^A-Za-z0-9]|$)`)},
	{sensitiveFilePath, regexp.MustCompile(`(?i)(?:^|[\s(\[「【])/(?:data|mnt|home|srv|var|etc|opt|tmp|dev|proc|users` +
		`|volume[0-9]*)/`)},
}

func inspectContent(text string) (sensitiveClass, bool) {
	for _, rule := range sensitiveContentRules {
		if rule.re.MatchString(text) {
			return rule.class, true
		}
	}
	return "", false
}
