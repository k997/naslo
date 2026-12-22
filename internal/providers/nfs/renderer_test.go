package nfs

// 渲染器测试族(naslo-0t4.4;形状照 smb renderer_test.go:拒绝矩阵 +
// 合法形状逐例字节钉)。
//
// 两条纪律贯穿全文件:
//   - 每个非法形状都是 typed 拒绝(errs.CodeSchemaInvalid),不是清洗后
//     静默通过,也不是 untyped 错误;
//   - 每个合法形状的输出用逐字节 golden 钉死(同输入恒同字节):期望
//     字节是测试文件里的字面量,不来自实现输出。

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"

	"naslo/internal/errs"
)

func canonicalInput() RenderInput {
	return RenderInput{
		InstanceUID: testUID,
		Exports: []ExportSpec{
			{Path: "/srv/nas/媒体库", Clients: []ClientSpec{
				{Pattern: "192.168.1.0/24"},
				{Pattern: "10.0.0.5", ReadOnly: true},
			}},
			{Path: "/srv/nas/docs", Clients: []ClientSpec{
				{Pattern: "docs.example", ReadOnly: true},
			}},
		},
	}
}

// testUID 是渲染钉测的固定实例 UID(pin- 前缀 + 22 字符,instance.ValidUID
// 钉形):期望字节是测试文件里的字面量,UID 也一样。
const testUID = "pin-test000000000000000000"

// goldenBody 是 canonicalInput 的逐字节期望输出。这份字面量是规格:渲染
// 改动一个字节,此测试红(§5.2 确定性字节输出)。
const goldenBody = `# Managed by naslo (nfs provider). Do not edit: NAS-owned fragment. instance pin-test000000000000000000
# Every client spec carries the pinned baseline: sync, root_squash,
# no_subtree_check, secure (reserved client ports).
/srv/nas/docs docs.example(ro,sync,root_squash,no_subtree_check,secure)
/srv/nas/媒体库 10.0.0.5(ro,sync,root_squash,no_subtree_check,secure) 192.168.1.0/24(rw,sync,root_squash,no_subtree_check,secure)
`

const goldenDigest = "b0ef78f0cef29364627f731c822e7a3772fe2a98743b7b7b7f96f20c7215523a"

func TestRenderGoldenBytesAndDigest(t *testing.T) {
	art, err := Render(canonicalInput())
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	if art.Body != goldenBody {
		t.Fatalf("byte pin broken:\n--- got ---\n%s\n--- want ---\n%s", art.Body, goldenBody)
	}
	sum := sha256.Sum256([]byte(art.Body))
	if want := hex.EncodeToString(sum[:]); art.Digest != want {
		t.Fatalf("digest %q not sha256 of body %q", art.Digest, want)
	}
	if art.Digest != goldenDigest {
		t.Fatalf("digest pin broken: %s, want %s", art.Digest, goldenDigest)
	}
}

func TestRenderDeterministicSameInputSameBytes(t *testing.T) {
	first, err := Render(canonicalInput())
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	for i := 0; i < 100; i++ {
		again, err := Render(canonicalInput())
		if err != nil {
			t.Fatalf("render %d: %v", i, err)
		}
		if again.Body != first.Body || again.Digest != first.Digest {
			t.Fatalf("render %d produced bytes/digest differing from the first render", i)
		}
	}
}

func TestRenderEntryOrderIndependentOfInputOrder(t *testing.T) {
	in := canonicalInput()
	reversed := in
	reversed.Exports = []ExportSpec{in.Exports[1], in.Exports[0]}
	a, err := Render(in)
	if err != nil {
		t.Fatal(err)
	}
	b, err := Render(reversed)
	if err != nil {
		t.Fatal(err)
	}
	if a.Body != b.Body || a.Digest != b.Digest {
		t.Fatal("entry order in the input must not change the rendered bytes")
	}
}

func TestRenderClientOrderIndependentOfInputOrder(t *testing.T) {
	in := canonicalInput()
	reversed := in
	reversed.Exports = []ExportSpec{in.Exports[0], in.Exports[1]}
	reversed.Exports[0].Clients = []ClientSpec{in.Exports[0].Clients[1], in.Exports[0].Clients[0]}
	a, err := Render(in)
	if err != nil {
		t.Fatal(err)
	}
	b, err := Render(reversed)
	if err != nil {
		t.Fatal(err)
	}
	if a.Body != b.Body || a.Digest != b.Digest {
		t.Fatal("client order in the input must not change the rendered bytes")
	}
}

// TestRenderReadOnlyAxisPinsDistinctDigests:rw/ro 是渲染事实的一部分,
// 两个方向的输入必须渲染成不同 digest(权限翻转不可能伪装成同一代)。
func TestRenderReadOnlyAxisPinsDistinctDigests(t *testing.T) {
	rw := RenderInput{InstanceUID: testUID, Exports: []ExportSpec{{Path: "/srv/nas/media",
		Clients: []ClientSpec{{Pattern: "192.168.1.0/24"}}}}}
	ro := rw
	ro.Exports = []ExportSpec{{Path: "/srv/nas/media",
		Clients: []ClientSpec{{Pattern: "192.168.1.0/24", ReadOnly: true}}}}
	a, err := Render(rw)
	if err != nil {
		t.Fatal(err)
	}
	b, err := Render(ro)
	if err != nil {
		t.Fatal(err)
	}
	if a.Digest == b.Digest {
		t.Fatal("rw and ro exports must render distinct digests")
	}
}

func TestRenderRefusalMatrix(t *testing.T) {
	goodClient := ClientSpec{Pattern: "192.168.1.0/24"}
	cases := []struct {
		name string
		in   RenderInput
	}{
		{"empty path", RenderInput{Exports: []ExportSpec{{Path: "", Clients: []ClientSpec{goodClient}}}}},
		{"relative path", RenderInput{Exports: []ExportSpec{{Path: "srv/nas", Clients: []ClientSpec{goodClient}}}}},
		{"root path", RenderInput{Exports: []ExportSpec{{Path: "/", Clients: []ClientSpec{goodClient}}}}},
		{"dot-dot path", RenderInput{Exports: []ExportSpec{{Path: "/srv/../etc", Clients: []ClientSpec{goodClient}}}}},
		{"dot-dot inside name", RenderInput{Exports: []ExportSpec{{Path: "/srv/nas/..hidden", Clients: []ClientSpec{goodClient}}}}},
		{"unclean path", RenderInput{Exports: []ExportSpec{{Path: "/srv//nas", Clients: []ClientSpec{goodClient}}}}},
		{"space in path (grammar splits on whitespace)", RenderInput{Exports: []ExportSpec{{Path: "/srv/nas/docs 2", Clients: []ClientSpec{goodClient}}}}},
		{"tab in path", RenderInput{Exports: []ExportSpec{{Path: "/srv/na\ts", Clients: []ClientSpec{goodClient}}}}},
		{"newline in path", RenderInput{Exports: []ExportSpec{{Path: "/srv/nas\n/etc", Clients: []ClientSpec{goodClient}}}}},
		{"CR in path", RenderInput{Exports: []ExportSpec{{Path: "/srv/nas\r", Clients: []ClientSpec{goodClient}}}}},
		{"comment char in path", RenderInput{Exports: []ExportSpec{{Path: "/srv/nas#x", Clients: []ClientSpec{goodClient}}}}},
		{"paren in path", RenderInput{Exports: []ExportSpec{{Path: "/srv/na(s)", Clients: []ClientSpec{goodClient}}}}},
		{"comma in path", RenderInput{Exports: []ExportSpec{{Path: "/srv/na,s", Clients: []ClientSpec{goodClient}}}}},
		{"trailing space in path", RenderInput{Exports: []ExportSpec{{Path: "/srv/nas ", Clients: []ClientSpec{goodClient}}}}},
		{"no clients", RenderInput{Exports: []ExportSpec{{Path: "/srv/nas/media"}}}},
		{"duplicate path", RenderInput{Exports: []ExportSpec{
			{Path: "/srv/nas/media", Clients: []ClientSpec{goodClient}},
			{Path: "/srv/nas/media", Clients: []ClientSpec{{Pattern: "10.0.0.5"}}},
		}}},
		{"empty pattern", RenderInput{Exports: []ExportSpec{{Path: "/srv/nas", Clients: []ClientSpec{{Pattern: ""}}}}}},
		{"space in pattern", RenderInput{Exports: []ExportSpec{{Path: "/srv/nas", Clients: []ClientSpec{{Pattern: "host a"}}}}}},
		{"flag-shaped pattern", RenderInput{Exports: []ExportSpec{{Path: "/srv/nas", Clients: []ClientSpec{{Pattern: "-ro"}}}}}},
		{"paren in pattern", RenderInput{Exports: []ExportSpec{{Path: "/srv/nas", Clients: []ClientSpec{{Pattern: "host(rw)"}}}}}},
		{"comma in pattern", RenderInput{Exports: []ExportSpec{{Path: "/srv/nas", Clients: []ClientSpec{{Pattern: "host,rw"}}}}}},
		{"comment char in pattern", RenderInput{Exports: []ExportSpec{{Path: "/srv/nas", Clients: []ClientSpec{{Pattern: "host#1"}}}}}},
		{"bracket in pattern", RenderInput{Exports: []ExportSpec{{Path: "/srv/nas", Clients: []ClientSpec{{Pattern: "[::1]"}}}}}},
		{"duplicate pattern", RenderInput{Exports: []ExportSpec{{Path: "/srv/nas", Clients: []ClientSpec{
			{Pattern: "hosta"}, {Pattern: "hosta"},
		}}}}},
		{"newline in pattern", RenderInput{InstanceUID: testUID, Exports: []ExportSpec{{Path: "/srv/nas", Clients: []ClientSpec{{Pattern: "host\nx(rw)"}}}}}},
		// IP/CIDR 语义腿(naslo-vjec):形似 IP 字面量/CIDR 前缀的 token
		// 必须通过语义校验——exportfs 对坏条目逐条报错并整体非零退出,
		// 一条坏 pattern 落盘会拖死全部 NFS 导出的装载。
		{"impossible prefix length", RenderInput{InstanceUID: testUID, Exports: []ExportSpec{{Path: "/srv/nas", Clients: []ClientSpec{{Pattern: "10.0.0.0/33"}}}}}},
		{"impossible IPv4 literal", RenderInput{InstanceUID: testUID, Exports: []ExportSpec{{Path: "/srv/nas", Clients: []ClientSpec{{Pattern: "999.1.2.3"}}}}}},
		{"double prefix length", RenderInput{InstanceUID: testUID, Exports: []ExportSpec{{Path: "/srv/nas", Clients: []ClientSpec{{Pattern: "10.0.0.0/8/16"}}}}}},
		{"impossible IPv6 literal", RenderInput{InstanceUID: testUID, Exports: []ExportSpec{{Path: "/srv/nas", Clients: []ClientSpec{{Pattern: "2001:db8::gg"}}}}}},
		// 实例 UID 槽是登记面铸的形状(pin-* 26 字符):走样 = 身份/互斥/
		// 授权静默分裂,typed 拒绝(smb RenderInput.InstanceUID 同门)。
		{"missing instance uid", RenderInput{Exports: []ExportSpec{{Path: "/srv/nas", Clients: []ClientSpec{goodClient}}}}},
		{"short instance uid", RenderInput{InstanceUID: "pin-short", Exports: []ExportSpec{{Path: "/srv/nas", Clients: []ClientSpec{goodClient}}}}},
		{"foreign-prefix instance uid", RenderInput{InstanceUID: "ext-notmintedbytheregistry", Exports: []ExportSpec{{Path: "/srv/nas", Clients: []ClientSpec{goodClient}}}}},
	}
	for _, tc := range cases {
		_, err := Render(tc.in)
		if !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Errorf("%s: err = %v, want SCHEMA_INVALID", tc.name, err)
		}
	}
}

// TestRenderAcceptsDocumentedAlphabet:合法形状逐例过渲染(钉住拒绝矩阵
// 没有误伤:CIDR、通配、netgroup、IPv6 裸地址、UTF-8 路径)。
func TestRenderAcceptsDocumentedAlphabet(t *testing.T) {
	in := RenderInput{InstanceUID: testUID, Exports: []ExportSpec{{Path: "/srv/nas/团队文档", Clients: []ClientSpec{
		{Pattern: "192.168.1.0/24"},
		{Pattern: "10.0.0.5", ReadOnly: true},
		{Pattern: "*.team.example"},
		{Pattern: "2001:db8::42", ReadOnly: true},
		{Pattern: "@nas-team"},
		{Pattern: "nas?1"},
	}}}}
	if _, err := Render(in); err != nil {
		t.Fatalf("documented alphabet must render: %v", err)
	}
}

// TestRenderEmptyInputRendersHeaderOnly:零导出是合法状态(binding 全部
// 停用 = 空片段,digest 随之前进——"空"是一个确定的代际身份,不是 nil)。
func TestRenderEmptyInputRendersHeaderOnly(t *testing.T) {
	art, err := Render(RenderInput{InstanceUID: testUID})
	if err != nil {
		t.Fatalf("empty render: %v", err)
	}
	wantHeader := managedHeaderFor(testUID)
	if !strings.HasPrefix(art.Body, wantHeader) {
		t.Fatalf("empty render must start with the managed header: %q", art.Body)
	}
	if strings.Contains(art.Body, "/srv") {
		t.Fatalf("empty render must not carry entries: %q", art.Body)
	}
	if art.Digest == goldenDigest {
		t.Fatal("the empty fragment must be a distinct generation from the golden one")
	}
}
