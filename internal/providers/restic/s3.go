package restic

// S3 对象存储会话面(naslo-dpt.5,architecture.md §8.1:Backup Target
// 支持远程/对象存储)。与 SFTPSession 同形:一次过桥的 typed 已解析事
// 实(寻址 + 凭据),凭据只走 executil 类 env 白名单,永不进 argv/
// 位置串/错误/日志。
//
// 真二进制钉死的语法(restic 0.19.1 + S3 协议服务,2026-10-06 竖切):
//
//   - s3:http://host:port/bucket[/prefix] — 明文 HTTP 端点(自托管
//     S3 服务的默认形态)必须显式携带 http:// scheme;裸 s3:host/bucket
//     形态被 restic 一律按 HTTPS 解释(对 HTTP 端点重试后失败)——
//     Location() 按 UseTLS 恒定产出这两种规范形态之一;
//   - 凭据经 AWS_ACCESS_KEY_ID / AWS_SECRET_ACCESS_KEY 环境变量传递,
//     无凭据时 restic 拒开仓库(s3.getCredentials: no credentials
//     found)——本面在 New 处提前 typed 拒绝,绝不匿名硬跑;
//   - bucket 必须先于 init 存在(restic 不建 bucket,"The specified
//     bucket does not exist.")——置备是调用方的置备责任,不是会话的。

import (
	"fmt"
	"strconv"
	"strings"
)

// S3Session is one approved S3 object-storage endpoint session. Addressing
// facts plus the resolved credentials (the session owns them ONLY as
// in-memory values crossing the executil env whitelist — never argv, never
// the location string, never an error or log face).
type S3Session struct {
	// Endpoint is the S3 service address: a DNS name or literal IP,
	// optionally ":port" (host[:port]; no scheme, no credentials, no
	// path, no query).
	Endpoint string
	// Bucket is the pre-provisioned bucket name (AWS name grammar).
	Bucket string
	// Prefix is the optional in-bucket repository directory (slash-
	// separated bare segments; no leading/trailing slash, no dot words).
	Prefix string
	// AccessKey/SecretKey are the resolved credentials. Validate never
	// echoes them; errors carry grammar words only.
	AccessKey string
	SecretKey string
	// UseTLS selects the location scheme: true → `s3:endpoint/...`
	// (restic's HTTPS default), false → `s3:http://endpoint/...` (the
	// pinned explicit-HTTP form — the bare form is always read as HTTPS
	// by the engine and can never serve a plaintext endpoint).
	UseTLS bool
}

// Validate refuses anything the typed face must not carry into a command
// or a stored location. The credential VALUES are never echoed.
func (s S3Session) Validate() error {
	if err := validateS3Endpoint(s.Endpoint); err != nil {
		return err
	}
	if err := validateS3Bucket(s.Bucket); err != nil {
		return err
	}
	if err := validateS3Prefix(s.Prefix); err != nil {
		return err
	}
	switch {
	case s.AccessKey == "" || len(s.AccessKey) > 255:
		return newSchemaErr("the S3 access key id must be 1..255 bytes", "accessKeyID.len", fmt.Sprint(len(s.AccessKey)))
	case !visibleASCIIRun(s.AccessKey):
		return newSchemaErr("the S3 access key id must be visible ASCII without spaces or control bytes")
	}
	switch {
	case s.SecretKey == "":
		return newSchemaErr("the S3 session requires its secret access key (no anonymous repository)")
	case len(s.SecretKey) > 255:
		return newSchemaErr("the S3 secret access key must not exceed 255 bytes", "secretAccessKey.len", fmt.Sprint(len(s.SecretKey)))
	case strings.ContainsAny(s.SecretKey, "\x00\n\r"):
		return newSchemaErr("the S3 secret access key must not contain NUL/newline bytes")
	}
	return nil
}

// Location composes the canonical restic S3 location from the declared
// facts (deterministic: the same session always composes the same
// location; Config.Location must be exactly this string — the coherence
// New enforces). The location NEVER carries credentials (any userinfo/
// query form is outside this grammar and refused at the parse face).
func (s S3Session) Location() string {
	if !s.UseTLS {
		return "s3:http://" + s.Endpoint + "/" + s.bucketPath()
	}
	return "s3:" + s.Endpoint + "/" + s.bucketPath()
}

// Env is the ONLY credential channel: the access/secret key pair rides
// executil's minimal explicit environment (the repo-bound classes
// whitelist exactly these keys), never argv.
func (s S3Session) Env() []string {
	return []string{
		envS3AccessKeyID + "=" + s.AccessKey,
		envS3SecretAccessKey + "=" + s.SecretKey,
	}
}

func (s S3Session) bucketPath() string {
	if s.Prefix == "" {
		return s.Bucket
	}
	return s.Bucket + "/" + s.Prefix
}

// S3Facts is the parsed ADDRESSING face of an s3: location (credentials
// never parse out of a location — a location that reads as carrying them
// is refused, never normalized).
type S3Facts struct {
	Endpoint string
	Bucket   string
	Prefix   string
	UseTLS   bool
}

// ParseS3Location parses and grammar-validates one restic s3: location
// into its addressing facts. Accepted canonical forms (真二进制钉死):
//
//	s3:endpoint/bucket[/prefix]          → UseTLS (restic's HTTPS default)
//	s3:https://endpoint/bucket[/prefix]  → UseTLS (explicit)
//	s3:http://endpoint/bucket[/prefix]   → plaintext endpoint
//
// A credential-bearing form (userinfo "@"), a query/fragment face, or any
// address part outside the grammar is a typed refusal — never normalized
// into facts, never silently accepted.
func ParseS3Location(loc string) (S3Facts, error) {
	rest, ok := strings.CutPrefix(loc, "s3:")
	if !ok || rest == "" {
		return S3Facts{}, newSchemaErr("the location must be an s3: URI", "location", loc)
	}
	useTLS := true
	switch {
	case strings.HasPrefix(rest, "http://"):
		useTLS = false
		rest = strings.TrimPrefix(rest, "http://")
	case strings.HasPrefix(rest, "https://"):
		rest = strings.TrimPrefix(rest, "https://")
	}
	// The location token is a single argv element and a stored row value:
	// whitespace, quotes and control bytes are outside the grammar, and
	// credentials/query/fragment faces are refused outright.
	if strings.ContainsAny(rest, " \t\n\r\"'@?#") || strings.ContainsRune(rest, 0) {
		return S3Facts{}, newSchemaErr(
			"the s3 location must not carry credentials, query, fragment, quotes or whitespace", "location", loc)
	}
	endpoint, path, ok := strings.Cut(rest, "/")
	if !ok || endpoint == "" || path == "" {
		return S3Facts{}, newSchemaErr(
			"the s3 location must be endpoint/bucket[/prefix]", "location", loc)
	}
	if strings.Contains(path, "//") {
		return S3Facts{}, newSchemaErr("the s3 location path must not contain empty segments", "location", loc)
	}
	bucket, prefix, _ := strings.Cut(path, "/")
	facts := S3Facts{Endpoint: endpoint, Bucket: bucket, Prefix: prefix, UseTLS: useTLS}
	if err := validateS3Endpoint(facts.Endpoint); err != nil {
		return S3Facts{}, err
	}
	if err := validateS3Bucket(facts.Bucket); err != nil {
		return S3Facts{}, err
	}
	if err := validateS3Prefix(facts.Prefix); err != nil {
		return S3Facts{}, err
	}
	return facts, nil
}

// validateS3Endpoint pins the endpoint grammar: host[:port] — no scheme,
// no credentials, no path, one colon at most with a numeric port.
func validateS3Endpoint(ep string) error {
	switch {
	case ep == "" || len(ep) > 253:
		return newSchemaErr("the S3 endpoint must be a host or host:port of 1..253 bytes", "endpoint.len", fmt.Sprint(len(ep)))
	case strings.HasPrefix(ep, "-"):
		return newSchemaErr("the S3 endpoint must not be flag-shaped", "endpoint", ep)
	case strings.ContainsAny(ep, "@/\\?#'\" \t\n\r"):
		return newSchemaErr("the S3 endpoint must not carry credentials, paths, quotes or whitespace", "endpoint", ep)
	case strings.Contains(ep, "://"):
		return newSchemaErr("the S3 endpoint is a bare host or host:port; the scheme belongs to the location form", "endpoint", ep)
	}
	host, port, hasPort := strings.Cut(ep, ":")
	if host == "" {
		return newSchemaErr("the S3 endpoint requires a host", "endpoint", ep)
	}
	if hasPort {
		p, err := strconv.Atoi(port)
		if err != nil || p < 1 || p > 65535 || strings.HasPrefix(port, "+") {
			return newSchemaErr("the S3 endpoint port must be 1..65535", "endpoint", ep)
		}
	}
	return nil
}

// validateS3Bucket pins the bucket name grammar (the AWS name rules: the
// same vocabulary every S3 service accepts): 3..63 bytes of lowercase
// letters, digits, dots and hyphens, beginning and ending alphanumeric,
// no consecutive dots. (The AWS "not an IP-shaped name" rule is NOT
// imposed: path-style addressing against self-hosted services legally
// serves such buckets.)
func validateS3Bucket(b string) error {
	switch {
	case len(b) < 3 || len(b) > 63:
		return newSchemaErr("the S3 bucket name must be 3..63 bytes", "bucket.len", fmt.Sprint(len(b)))
	}
	for i := 0; i < len(b); i++ {
		c := b[i]
		switch {
		case c >= 'a' && c <= 'z' || c >= '0' && c <= '9':
		case c == '.' || c == '-':
			if c == '.' && i > 0 && b[i-1] == '.' {
				return newSchemaErr("the S3 bucket name must not contain consecutive dots", "bucket", b)
			}
		default:
			return newSchemaErr("the S3 bucket name must be lowercase letters, digits, dots and hyphens", "bucket", b)
		}
	}
	if first, last := b[0], b[len(b)-1]; !isAlnumASCII(first) || !isAlnumASCII(last) {
		return newSchemaErr("the S3 bucket name must begin and end with a letter or digit", "bucket", b)
	}
	return nil
}

// validateS3Prefix pins the optional in-bucket prefix grammar: bare
// segments of [A-Za-z0-9._-], no empty/dot segments, no leading or
// trailing slash (the slash separators belong to the location form).
func validateS3Prefix(p string) error {
	if p == "" {
		return nil
	}
	if len(p) > 1024 {
		return newSchemaErr("the S3 prefix must not exceed 1024 bytes", "prefix.len", fmt.Sprint(len(p)))
	}
	if strings.HasPrefix(p, "/") || strings.HasSuffix(p, "/") {
		return newSchemaErr("the S3 prefix is a bare in-bucket path without leading or trailing slash", "prefix", p)
	}
	for _, seg := range strings.Split(p, "/") {
		switch {
		case seg == "" || seg == "." || seg == "..":
			return newSchemaErr("the S3 prefix segments must be bare name tokens (no empty or dot words)", "prefix", p)
		}
		for i := 0; i < len(seg); i++ {
			c := seg[i]
			if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' ||
				c == '.' || c == '_' || c == '-') {
				return newSchemaErr("the S3 prefix segments must be letters, digits, dots, underscores and hyphens", "prefix", p)
			}
		}
	}
	return nil
}

func isAlnumASCII(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
}

// visibleASCIIRun reports whether s is entirely visible ASCII 0x21..0x7E
// (no space, no control bytes) — the access key id face.
func visibleASCIIRun(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < 0x21 || s[i] > 0x7E {
			return false
		}
	}
	return true
}
