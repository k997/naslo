package s3gateway

// 最小 S3 协议面客户端(naslo-lim.5;§5.2 观察/验证面)。零新依赖:
// SigV4 用 stdlib(crypto/hmac + crypto/sha256,webdav 以 net/http 承载
// 协议探测的同款姿势),XML 解析用 encoding/xml,样本逐字节来自真机
// v1.8.0(testdata/,解析钉测见 s3client_test.go)。
//
// 面积刻意最小——观察与验证需要的动词,不是通用 S3 SDK:
//   - Health:GET <health path>(未签名;实机 200「OK」)
//   - ListBuckets:GET /(SigV4;实机 ListAllMyBucketsResult 形状)
//   - HeadBucket:HEAD /<bucket>(实机:200 存在 / 404 缺席 / 403 不可判)
//   - ListObjectsV2:GET /<bucket>?list-type=2(实机 ListBucketResult 形状;
//     外部 POSIX 写入的对象 ETag 为空——§5.3 外部修改可见性的证据形状)
//   - GetBucketPolicy:GET /<bucket>?policy(实机:无策略 → 404
//     NoSuchBucketPolicy;有策略 → 原样返回所存文档字节)
//   - PutBucketPolicy:PUT /<bucket>?policy(实机:roundtrip 逐字)
//
// 凭据纪律:客户端只持有装配层注入的探测凭据(= 网关 root/admin 角色
// 凭据,ProbeCredentials);凭据不出现在任何错误文本或证据 Detail 里
// (smb 密码只走 stdin 的同族纪律)。

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"
)

// S3Error 是协议面返回的 S3 错误 XML 的 typed 形状(实机样本:
// <Error><Code>…</Code><Message>…</Message><RequestId>…</RequestId>…)。
// Code 是后端事实词汇(NoSuchBucket/NoSuchBucketPolicy/AccessDenied/
// SignatureDoesNotMatch/InvalidAccessKeyId…),观察面按 Code 分诊。
type S3Error struct {
	Status    int
	Code      string
	Message   string
	RequestID string
}

func (e *S3Error) Error() string {
	return fmt.Sprintf("s3 %s (http %d): %s", e.Code, e.Status, e.Message)
}

// Client 是协议面客户端。零值不可用;NewClient 装配。
type Client struct {
	// Base 是网关 S3 端点(如 "http://127.0.0.1:7480" 或 https)。
	Base string
	// AccessKey/SecretKey 是探测凭据(装配层注入;root 或 admin 角色)。
	AccessKey string
	SecretKey string
	// Region 是 SigV4 region(与网关 --region 一致)。
	Region string
	// TLSInsecure 跳过证书核验(自签网关的显式探测配置;装配声明)。
	TLSInsecure bool
	// Timeout 是单请求预算(零值用 DefaultProbeTimeout)。
	Timeout time.Duration

	http *http.Client
}

// DefaultProbeTimeout 是单请求探测预算(宁可 Unknown 也不挂观察面)。
const DefaultProbeTimeout = 5 * time.Second

// NewClient builds a production client.
func NewClient(base, accessKey, secretKey, region string, tlsInsecure bool) *Client {
	return &Client{
		Base:        strings.TrimSuffix(base, "/"),
		AccessKey:   accessKey,
		SecretKey:   secretKey,
		Region:      region,
		TLSInsecure: tlsInsecure,
		Timeout:     DefaultProbeTimeout,
	}
}

func (c *Client) httpClient() *http.Client {
	if c.http == nil {
		c.http = &http.Client{
			Timeout: c.Timeout,
			Transport: &http.Transport{
				DisableKeepAlives: true, // 证据通道零历史(webdav DefaultProbeClient 同款)
				TLSClientConfig:   &tls.Config{InsecureSkipVerify: c.TLSInsecure},
			},
		}
	}
	return c.http
}

// Bucket 是 ListBuckets 里的一条(bucket = 网关根下一级子目录,实机钉死)。
type Bucket struct {
	Name         string
	CreationDate string
	BucketRegion string
}

// Object 是 ListObjectsV2 里的一条。ETag 可为空(外部 POSIX 写入的对象
// 无 xattr 元数据,实机 raw XML 钉死)——空 ETag 是「非本网关写入」的
// 诚实标记,不是解析失败。
type Object struct {
	Key          string
	Size         int64
	ETag         string
	LastModified string
	StorageClass string
}

// Health probes the gateway health endpoint (unsigned). GET <health> 200
// 是正面;其余如实携带状态码/传输错误。
func (c *Client) Health(ctx context.Context, healthPath string) error {
	cctx, cancel := context.WithTimeout(ctx, c.Timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(cctx, http.MethodGet, c.Base+healthPath, nil)
	if err != nil {
		return fmt.Errorf("health probe: %w", err)
	}
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<12))
	if resp.StatusCode != http.StatusOK {
		return &S3Error{Status: resp.StatusCode, Code: "HealthNon200",
			Message: fmt.Sprintf("health endpoint answered %d", resp.StatusCode)}
	}
	return nil
}

// ListBuckets 枚举网关 bucket 集(SIGv4 签名,root 角色)。
func (c *Client) ListBuckets(ctx context.Context) ([]Bucket, error) {
	body, err := c.do(ctx, http.MethodGet, "/", "", nil)
	if err != nil {
		return nil, err
	}
	var doc struct {
		XMLName xml.Name `xml:"ListAllMyBucketsResult"`
		Owner   struct {
			ID string `xml:"ID"`
		} `xml:"Owner"`
		Buckets []struct {
			Name         string `xml:"Name"`
			CreationDate string `xml:"CreationDate"`
			BucketRegion string `xml:"BucketRegion"`
		} `xml:"Buckets>Bucket"`
	}
	if err := xml.Unmarshal(body, &doc); err != nil {
		return nil, fmt.Errorf("list-buckets: response does not parse as ListAllMyBucketsResult: %w", err)
	}
	out := make([]Bucket, 0, len(doc.Buckets))
	for _, b := range doc.Buckets {
		out = append(out, Bucket{Name: b.Name, CreationDate: b.CreationDate, BucketRegion: b.BucketRegion})
	}
	return out, nil
}

// HeadBucket probes one bucket's presence: nil = 200 存在;*S3Error 携带
// 后端事实(404 缺席 / 403 不可判定——S3 语义下 403 同时掩盖「缺席」与
// 「无权」,观察面一律按 Unknown 分诊,不猜)。
func (c *Client) HeadBucket(ctx context.Context, bucket string) error {
	_, err := c.do(ctx, http.MethodHead, "/"+bucket, "", nil)
	return err
}

// ListObjectsV2 读取一个 bucket 的对象首页(探测面不做分页遍历;IsTruncated
// 如实返回,证据面如实携带「首页」事实)。
func (c *Client) ListObjectsV2(ctx context.Context, bucket string) (objects []Object, truncated bool, err error) {
	body, err := c.do(ctx, http.MethodGet, "/"+bucket, "list-type=2", nil)
	if err != nil {
		return nil, false, err
	}
	var doc struct {
		XMLName     xml.Name `xml:"ListBucketResult"`
		Name        string   `xml:"Name"`
		IsTruncated bool     `xml:"IsTruncated"`
		Contents    []struct {
			Key          string `xml:"Key"`
			Size         int64  `xml:"Size"`
			ETag         string `xml:"ETag"`
			LastModified string `xml:"LastModified"`
			StorageClass string `xml:"StorageClass"`
		} `xml:"Contents"`
	}
	if err := xml.Unmarshal(body, &doc); err != nil {
		return nil, false, fmt.Errorf("list-objects: response does not parse as ListBucketResult: %w", err)
	}
	for _, o := range doc.Contents {
		objects = append(objects, Object{
			Key: o.Key, Size: o.Size, ETag: o.ETag,
			LastModified: o.LastModified, StorageClass: o.StorageClass,
		})
	}
	return objects, doc.IsTruncated, nil
}

// ErrNoSuchBucketPolicy 由 GetBucketPolicy 在 404 NoSuchBucketPolicy 时
// 返回(无策略是声明的缺席状态,不是失败)。
var ErrNoSuchBucketPolicy = fmt.Errorf("no bucket policy")

// GetBucketPolicy reads the live policy bytes; ErrNoSuchBucketPolicy when
// the backend answers 404 NoSuchBucketPolicy(声明的「无策略」态)。
func (c *Client) GetBucketPolicy(ctx context.Context, bucket string) (string, error) {
	body, err := c.do(ctx, http.MethodGet, "/"+bucket, "policy", nil)
	if err != nil {
		var s3err *S3Error
		if asS3Error(err, &s3err) && s3err.Code == "NoSuchBucketPolicy" {
			return "", ErrNoSuchBucketPolicy
		}
		return "", err
	}
	return string(body), nil
}

// PutBucketPolicy applies the document bytes(实机 roundtrip:后端原样
// 保存文档字符串,观察面据此做字节级写后读比对)。
func (c *Client) PutBucketPolicy(ctx context.Context, bucket, doc string) error {
	_, err := c.do(ctx, http.MethodPut, "/"+bucket, "policy", []byte(doc))
	return err
}

// DeleteBucketPolicy removes the live policy(实机:exit 0;之后
// GetBucketPolicy → NoSuchBucketPolicy——「无策略」是声明的缺席态)。
func (c *Client) DeleteBucketPolicy(ctx context.Context, bucket string) error {
	_, err := c.do(ctx, http.MethodDelete, "/"+bucket, "policy", nil)
	return err
}

// asS3Error 是 errors.As 的本包形状(errors 包依赖从简;调用方也可以直接
// errors.As)。
func asS3Error(err error, target **S3Error) bool {
	for err != nil {
		if e, ok := err.(*S3Error); ok {
			*target = e
			return true
		}
		u, ok := err.(interface{ Unwrap() error })
		if !ok {
			return false
		}
		err = u.Unwrap()
	}
	return false
}

// do 签名并执行一个协议面请求,返回 2xx 的响应体;非 2xx 解析 S3 错误
// XML(解析不出 → 后端事实缺失,如实携带状态码与被截断的前缀,不编造
// Code)。
func (c *Client) do(ctx context.Context, method, path, rawQuery string, body []byte) ([]byte, error) {
	cctx, cancel := context.WithTimeout(ctx, c.Timeout)
	defer cancel()
	u := c.Base + path
	if rawQuery != "" {
		u += "?" + rawQuery
	}
	var rdr io.Reader
	if body != nil {
		rdr = strings.NewReader(string(body))
	}
	req, err := http.NewRequestWithContext(cctx, method, u, rdr)
	if err != nil {
		return nil, fmt.Errorf("s3 request: %w", err)
	}
	c.sign(req, body)
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	payload, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, fmt.Errorf("s3 response read: %w", err)
	}
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return payload, nil
	}
	s3err := &S3Error{Status: resp.StatusCode}
	var doc struct {
		Code      string `xml:"Code"`
		Message   string `xml:"Message"`
		RequestID string `xml:"RequestId"`
	}
	if jerr := xml.Unmarshal(payload, &doc); jerr == nil && doc.Code != "" {
		s3err.Code, s3err.Message, s3err.RequestID = doc.Code, doc.Message, doc.RequestID
	} else {
		head := string(payload)
		if len(head) > 200 {
			head = head[:200]
		}
		s3err.Code = "NonS3Error"
		s3err.Message = fmt.Sprintf("non-XML answer at http %d: %q", resp.StatusCode, head)
	}
	return nil, s3err
}

// sign applies SigV4 (service "s3", unsigned-payload derivation from the
// real body hash). The canonical request follows the AWS spec: sorted
// URI-encoded query pairs, the host/x-amz-content-sha256/x-amz-date header
// set, SHA-256 payload hash. 凭据只进 Authorization 头,绝不进错误文本。
func (c *Client) sign(req *http.Request, body []byte) {
	now := time.Now().UTC()
	amzDate := now.Format("20060102T150405Z")
	dateStamp := now.Format("20060102")
	payloadHash := sha256Hex(body)

	req.Header.Set("X-Amz-Date", amzDate)
	req.Header.Set("X-Amz-Content-Sha256", payloadHash)

	canonicalURI := req.URL.EscapedPath()
	if canonicalURI == "" {
		canonicalURI = "/"
	}
	canonicalQuery := canonicalQueryOf(req.URL.RawQuery)
	canonicalHeaders := "host:" + req.URL.Host + "\n" +
		"x-amz-content-sha256:" + payloadHash + "\n" +
		"x-amz-date:" + amzDate + "\n"
	signedHeaders := "host;x-amz-content-sha256;x-amz-date"
	canonicalRequest := strings.Join([]string{
		req.Method, canonicalURI, canonicalQuery, canonicalHeaders, signedHeaders, payloadHash,
	}, "\n")

	scope := strings.Join([]string{dateStamp, c.Region, "s3", "aws4_request"}, "/")
	crSum := sha256.Sum256([]byte(canonicalRequest))
	stringToSign := strings.Join([]string{
		"AWS4-HMAC-SHA256", amzDate, scope, hex.EncodeToString(crSum[:]),
	}, "\n")

	kDate := hmacSHA256([]byte("AWS4"+c.SecretKey), dateStamp)
	kRegion := hmacSHA256(kDate, c.Region)
	kService := hmacSHA256(kRegion, "s3")
	kSigning := hmacSHA256(kService, "aws4_request")
	signature := hex.EncodeToString(hmacSHA256(kSigning, stringToSign))
	req.Header.Set("Authorization", fmt.Sprintf(
		"AWS4-HMAC-SHA256 Credential=%s/%s, SignedHeaders=%s, Signature=%s",
		c.AccessKey, scope, signedHeaders, signature))
}

// canonicalQueryOf URI-encodes and sorts the query pairs per the SigV4
// canonical form (a valueless parameter carries an empty value).
func canonicalQueryOf(rawQuery string) string {
	if rawQuery == "" {
		return ""
	}
	pairs := strings.Split(rawQuery, "&")
	encoded := make([]string, 0, len(pairs))
	for _, p := range pairs {
		k, v, _ := strings.Cut(p, "=")
		encoded = append(encoded, uriEncode(k)+"="+uriEncode(v))
	}
	sort.Strings(encoded)
	return strings.Join(encoded, "&")
}

// uriEncode 是 SigV4 的 AWS 变体:除了 [A-Za-z0-9-_.~] 全部百分号编码。
func uriEncode(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		ch := s[i]
		switch {
		case ch >= 'A' && ch <= 'Z', ch >= 'a' && ch <= 'z', ch >= '0' && ch <= '9',
			ch == '-', ch == '_', ch == '.', ch == '~':
			b.WriteByte(ch)
		default:
			fmt.Fprintf(&b, "%%%02X", ch)
		}
	}
	return b.String()
}

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func hmacSHA256(key []byte, data string) []byte {
	h := hmac.New(sha256.New, key)
	h.Write([]byte(data))
	return h.Sum(nil)
}
