package s3gateway

// S3 协议面客户端钉测(naslo-lim.5):XML 解析逐字节钉死在真机样本
// (testdata/,v1.8.0 抓取);签名/查询规范化单元钉测;错误分诊与
// ErrNoSuchBucketPolicy 语义经 httptest 假面覆盖(真机竖切在
// vertical_docker_test.go)。

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func mustReadTestdata(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatalf("read testdata %s: %v", name, err)
	}
	return string(b)
}

func TestListBucketsParsesLiveSample(t *testing.T) {
	sample := mustReadTestdata(t, "listbuckets.xml")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/" {
			t.Errorf("ListBuckets wire = %s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("Authorization") == "" || !strings.HasPrefix(r.Header.Get("Authorization"), "AWS4-HMAC-SHA256") {
			t.Errorf("ListBuckets carried no SigV4 Authorization header")
		}
		w.Write([]byte(sample))
	}))
	defer srv.Close()

	c := NewClient(srv.URL, "AKIA01ROOTTESTKEY", "secret", "us-east-1", false)
	buckets, err := c.ListBuckets(context.Background())
	if err != nil {
		t.Fatalf("ListBuckets: %v", err)
	}
	if len(buckets) != 2 {
		t.Fatalf("got %d buckets, want 2 (sample bytes)", len(buckets))
	}
	if buckets[0].Name != "link-bucket" || buckets[1].Name != "real-dir" {
		t.Fatalf("bucket names = %v", buckets)
	}
	if buckets[0].BucketRegion != "us-east-1" || buckets[0].CreationDate == "" {
		t.Fatalf("bucket fields lost: %+v", buckets[0])
	}
}

func TestListObjectsParsesLiveSampleWithEmptyETags(t *testing.T) {
	// 实机样本的关键证据形状:外部 POSIX 写入的对象 ETag 为空(inside.txt、
	// n1.txt),网关写入的对象带真 ETag(v.txt)——空 ETag 是「非本网关
	// 写入」的诚实标记,解析绝不折算成错误。
	sample := mustReadTestdata(t, "listobjects.xml")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/link-bucket" || r.URL.RawQuery != "list-type=2" {
			t.Errorf("ListObjectsV2 wire = %s", r.URL.RequestURI())
		}
		w.Write([]byte(sample))
	}))
	defer srv.Close()

	c := NewClient(srv.URL, "AKIA01ROOTTESTKEY", "secret", "us-east-1", false)
	objects, truncated, err := c.ListObjectsV2(context.Background(), "link-bucket")
	if err != nil {
		t.Fatalf("ListObjectsV2: %v", err)
	}
	if truncated {
		t.Fatal("sample says IsTruncated=false")
	}
	if len(objects) != 3 {
		t.Fatalf("got %d objects, want 3", len(objects))
	}
	if objects[0].Key != "inside.txt" || objects[0].ETag != "" || objects[0].Size != 12 {
		t.Fatalf("external-write object lost its shape: %+v", objects[0])
	}
	if objects[2].Key != "v.txt" || objects[2].ETag == "" {
		t.Fatalf("gateway-written object lost its ETag: %+v", objects[2])
	}
}

func TestS3ErrorParsingFromLiveSamples(t *testing.T) {
	cases := []struct {
		file     string
		status   int
		wantCode string
	}{
		{"error-accessdenied.xml", 403, "AccessDenied"},
		{"error-nosuchbucket.xml", 404, "NoSuchBucket"},
	}
	for _, tc := range cases {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(tc.status)
			w.Write([]byte(mustReadTestdata(t, tc.file)))
		}))
		c := NewClient(srv.URL, "AK", "SK", "us-east-1", false)
		_, err := c.ListBuckets(context.Background())
		srv.Close()
		var s3err *S3Error
		if !errors.As(err, &s3err) {
			t.Fatalf("%s: want *S3Error, got %v", tc.file, err)
		}
		if s3err.Code != tc.wantCode || s3err.Status != tc.status {
			t.Fatalf("%s: code=%s status=%d, want %s/%d", tc.file, s3err.Code, s3err.Status, tc.wantCode, tc.status)
		}
		if s3err.RequestID == "" {
			t.Fatalf("%s: RequestId lost", tc.file)
		}
	}
}

func TestGetBucketPolicyAbsentSemantics(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.RawQuery != "policy" {
			t.Errorf("GetBucketPolicy wire = %s %s", r.Method, r.URL.RawQuery)
		}
		w.WriteHeader(404)
		w.Write([]byte(mustReadTestdata(t, "error-nosuchbucket.xml")))
	}))
	defer srv.Close()
	c := NewClient(srv.URL, "AK", "SK", "us-east-1", false)
	// 后端答的是 NoSuchBucket(样本文本),不是 NoSuchBucketPolicy——
	// 只有后者映射「声明的缺席态」。
	_, err := c.GetBucketPolicy(context.Background(), "media")
	if err == nil || errors.Is(err, ErrNoSuchBucketPolicy) {
		t.Fatalf("NoSuchBucket must NOT fold into the declared-absence sentinel, got %v", err)
	}

	policySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(404)
		w.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?>
<Error><Code>NoSuchBucketPolicy</Code><Message>The bucket policy does not exist.</Message><RequestId>R</RequestId><HostId>H</HostId></Error>`))
	}))
	defer policySrv.Close()
	c2 := NewClient(policySrv.URL, "AK", "SK", "us-east-1", false)
	if _, err := c2.GetBucketPolicy(context.Background(), "media"); !errors.Is(err, ErrNoSuchBucketPolicy) {
		t.Fatalf("NoSuchBucketPolicy must map to the declared-absence sentinel, got %v", err)
	}
}

func TestPutAndDeleteBucketPolicyWire(t *testing.T) {
	var gotPut, gotDelete bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodPut:
			if r.URL.RawQuery != "policy" {
				t.Errorf("PutBucketPolicy query = %q", r.URL.RawQuery)
			}
			gotPut = true
			w.WriteHeader(200)
		case http.MethodDelete:
			gotDelete = true
			w.WriteHeader(204)
		default:
			t.Errorf("unexpected method %s", r.Method)
		}
	}))
	defer srv.Close()
	c := NewClient(srv.URL, "AK", "SK", "us-east-1", false)
	if err := c.PutBucketPolicy(context.Background(), "media", policyDocument("media", []Grant{
		{Account: "AKIA01AKEY", Actions: []string{"s3:GetObject"}},
	})); err != nil {
		t.Fatalf("PutBucketPolicy: %v", err)
	}
	if err := c.DeleteBucketPolicy(context.Background(), "media"); err != nil {
		t.Fatalf("DeleteBucketPolicy: %v", err)
	}
	if !gotPut || !gotDelete {
		t.Fatalf("put=%v delete=%v", gotPut, gotDelete)
	}
}

func TestSigV4CanonicalQueryAndEncoding(t *testing.T) {
	// AWS SigV4 规范形状(官方测试向量同款规则)。
	if got := canonicalQueryOf("list-type=2"); got != "list-type=2" {
		t.Fatalf("canonical single pair = %q", got)
	}
	if got := canonicalQueryOf("b=2&a=1"); got != "a=1&b=2" {
		t.Fatalf("canonical sort = %q", got)
	}
	if got := canonicalQueryOf("policy"); got != "policy=" {
		t.Fatalf("valueless param = %q (AWS canonical carries the empty value)", got)
	}
	if got := uriEncode("a b/c+d"); got != "a%20b%2Fc%2Bd" {
		t.Fatalf("uriEncode = %q", got)
	}
	if got := uriEncode("a~b-c_d.e"); got != "a~b-c_d.e" {
		t.Fatalf("unreserved set must survive: %q", got)
	}
}

func TestCredentialsNeverLeakIntoErrors(t *testing.T) {
	secret := "TOPSECRET-VALUE"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(500)
		w.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?>
<Error><Code>InternalError</Code><Message>boom</Message><RequestId>R</RequestId><HostId>H</HostId></Error>`))
	}))
	defer srv.Close()
	c := NewClient(srv.URL, "AKIA01KEY", secret, "us-east-1", false)
	_, err := c.ListBuckets(context.Background())
	if err == nil {
		t.Fatal("want error")
	}
	if strings.Contains(err.Error(), secret) {
		t.Fatal("the secret leaked into the error text")
	}
}
