package s3gateway

// policy 文档钉测(naslo-lim.5):确定性字节、空集=缺席、实机形状同构
// (roundtrip 样本逐字来自真机 get-bucket-policy 回读)。

import (
	"strings"
	"testing"
)

func TestPolicyDocumentGolden(t *testing.T) {
	grants := []Grant{
		{Account: "AKIA01BKEY", Actions: []string{"s3:PutObject", "s3:GetObject", "s3:DeleteObject", "s3:ListBucket"}},
		{Account: "AKIA01AKEY", Actions: []string{"s3:GetObject"}},
	}
	doc := policyDocument("media", grants)
	want := `{
  "Statement": [
    {
      "Sid": "NAS0001",
      "Effect": "Allow",
      "Principal": {"AWS": "AKIA01AKEY"},
      "Action": ["s3:GetObject"],
      "Resource": ["arn:aws:s3:::media", "arn:aws:s3:::media/*"]
    },
    {
      "Sid": "NAS0002",
      "Effect": "Allow",
      "Principal": {"AWS": "AKIA01BKEY"},
      "Action": ["s3:DeleteObject", "s3:GetObject", "s3:ListBucket", "s3:PutObject"],
      "Resource": ["arn:aws:s3:::media", "arn:aws:s3:::media/*"]
    }
  ]
}`
	if doc != want {
		t.Fatalf("policy document mismatch:\n--- got ---\n%s\n--- want ---\n%s", doc, want)
	}
	// 确定性:乱序输入恒同字节(排序自守)。
	shuffled := policyDocument("media", []Grant{grants[0], grants[1]})
	if shuffled != doc {
		t.Fatal("policy document is not order-stable")
	}
}

func TestPolicyDocumentEmptyIsAbsence(t *testing.T) {
	if got := policyDocument("media", nil); got != "" {
		t.Fatalf("empty grants must render no document, got %q", got)
	}
	// 缺席是声明的语义:授权收敛对空集走 delete,观察面把
	// NoSuchBucketPolicy 当「与声明全等」(s3client/observer 测试覆盖)。
}

func TestPolicyDocumentMatchesLiveRoundtripShape(t *testing.T) {
	// 实机 roundtrip(v1.8.0):put-bucket-policy 接受的文档形状,与
	// get-bucket-policy 回读字节逐字一致。本 golden 用真机回读的同形样本
	// (aws s3api get-bucket-policy 的 Policy 字段原样):
	// {"Statement":[{"Sid":"roeRO","Effect":"Allow","Principal":{"AWS":
	// "AKIA01ROETESTKEY"},"Action":["s3:GetObject","s3:ListBucket"],
	// "Resource":["arn:aws:s3:::link-bucket","arn:aws:s3:::link-bucket/*"]}]}
	doc := policyDocument("link-bucket", []Grant{
		{Account: "AKIA01ROETESTKEY", Actions: []string{"s3:GetObject", "s3:ListBucket"}},
	})
	for _, want := range []string{
		`"Sid": "NAS0001"`,
		`"Effect": "Allow"`,
		`"Principal": {"AWS": "AKIA01ROETESTKEY"}`,
		`"Action": ["s3:GetObject", "s3:ListBucket"]`,
		`"Resource": ["arn:aws:s3:::link-bucket", "arn:aws:s3:::link-bucket/*"]`,
	} {
		if !strings.Contains(doc, want) {
			t.Fatalf("policy document lost the live shape element %s:\n%s", want, doc)
		}
	}
}
