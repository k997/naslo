package webdav

// 渲染器测试族(naslo-0t4.4;形状照 smb/nfs renderer_test.go:拒绝矩阵 +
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

	"naslo/internal/domain/identity/rights"
	"naslo/internal/errs"
)

func canonicalInput() RenderInput {
	// 授权行覆盖四态:docs(ro 轴)带 RW+DENY(RW 行在只读轴上有效权限
	// 折叠为 RO——源字节不改写产品行,见 authz.go),影视库(rw 轴)带
	// RW+NONE+DENY。行序无关(发射按主体字节序)。
	return RenderInput{
		Endpoint: Endpoint{Address: "127.0.0.1", Port: 8442},
		Mounts: []MountSpec{
			{Name: "影视库", Path: "/srv/nas/媒体库", ReadOnly: false,
				Access: []PrincipalAccess{
					{Principal: "mallory", Access: rights.DisplayDeny},
					{Principal: "alice", Access: rights.DisplayReadWrite},
					{Principal: "bob", Access: rights.DisplayNone},
				}},
			{Name: "docs", Path: "/srv/nas/团队 文档", ReadOnly: true,
				Access: []PrincipalAccess{
					{Principal: "mallory", Access: rights.DisplayDeny},
					{Principal: "alice", Access: rights.DisplayReadWrite},
				}},
		},
	}
}

// goldenBody 是 canonicalInput 的逐字节期望输出。这份字面量是规格:渲染
// 改动一个字节,此测试红(§5.2 确定性字节输出)。mounts 按名称字节序
// (docs < 影视库);授权行(naslo-klu ②)紧随其 mount 行、按主体字节序;
// 路径内部的空格是合法路径字节。
const goldenBody = `# Managed by naslo (webdav provider). Do not edit: NAS-owned serving plan.
listen 127.0.0.1:8442
mount docs -> /srv/nas/团队 文档 (read-only=yes)
authz docs alice RW
authz docs mallory DENY
mount 影视库 -> /srv/nas/媒体库 (read-only=no)
authz 影视库 alice RW
authz 影视库 bob NONE
authz 影视库 mallory DENY
`

const goldenDigest = "78b3b961bb45b0b224732c01058db54941c6f09c98128131ecf969343cede92c"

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
	a, err := Render(canonicalInput())
	if err != nil {
		t.Fatal(err)
	}
	b, err := Render(canonicalInput())
	if err != nil {
		t.Fatal(err)
	}
	if a.Body != b.Body || a.Digest != b.Digest {
		t.Fatalf("same input rendered differently:\n%s\nvs\n%s", a.Body, b.Body)
	}
}

func TestRenderMountOrderIndependentOfInputOrder(t *testing.T) {
	in := RenderInput{
		Endpoint: Endpoint{Address: "127.0.0.1", Port: 8442},
		Mounts: []MountSpec{
			{Name: "影视库", Path: "/srv/nas/媒体库", ReadOnly: false,
				Access: canonicalInput().Mounts[0].Access},
			{Name: "docs", Path: "/srv/nas/docs", ReadOnly: true,
				Access: canonicalInput().Mounts[1].Access},
		},
	}
	a, err := Render(in)
	if err != nil {
		t.Fatal(err)
	}
	in.Mounts[0], in.Mounts[1] = in.Mounts[1], in.Mounts[0]
	b, err := Render(in)
	if err != nil {
		t.Fatal(err)
	}
	if a.Body != b.Body || a.Digest != b.Digest {
		t.Fatalf("mount order changed the bytes:\n%s\nvs\n%s", a.Body, b.Body)
	}
}

func TestRenderReadOnlyAxisPinsDistinctDigests(t *testing.T) {
	rows := []PrincipalAccess{{Principal: "alice", Access: rights.DisplayReadWrite}}
	rw, err := Render(RenderInput{
		Endpoint: Endpoint{Address: "127.0.0.1", Port: 9001},
		Mounts:   []MountSpec{{Name: "docs", Path: "/srv/nas/docs", ReadOnly: false, Access: rows}},
	})
	if err != nil {
		t.Fatal(err)
	}
	ro, err := Render(RenderInput{
		Endpoint: Endpoint{Address: "127.0.0.1", Port: 9001},
		Mounts:   []MountSpec{{Name: "docs", Path: "/srv/nas/docs", ReadOnly: true, Access: rows}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if rw.Digest == ro.Digest {
		t.Fatal("the read-only axis must change the generation identity")
	}
	if !strings.Contains(rw.Body, "(read-only=no)") || !strings.Contains(ro.Body, "(read-only=yes)") {
		t.Fatalf("axis not emitted: %q / %q", rw.Body, ro.Body)
	}
}

func TestRenderEmptyMountsRendersHeaderAndListen(t *testing.T) {
	art, err := Render(RenderInput{Endpoint: Endpoint{Address: "127.0.0.1", Port: 8442}})
	if err != nil {
		t.Fatalf("an empty plan is a legal generation (nothing exposed): %v", err)
	}
	want := "# Managed by naslo (webdav provider). Do not edit: NAS-owned serving plan.\n" +
		"listen 127.0.0.1:8442\n"
	if art.Body != want {
		t.Fatalf("empty plan = %q, want %q", art.Body, want)
	}
}

// TestRenderRefusalMatrix:每个非法形状都是 typed 422——注入面与形状
// 冲突在触宿主之前拒绝,绝不静默清洗。
func TestRenderRefusalMatrix(t *testing.T) {
	base := func() RenderInput {
		return RenderInput{
			Endpoint: Endpoint{Address: "127.0.0.1", Port: 8442},
			Mounts: []MountSpec{{Name: "docs", Path: "/srv/nas/docs",
				Access: []PrincipalAccess{{Principal: "alice", Access: rights.DisplayReadWrite}}}},
		}
	}
	cases := []struct {
		name string
		mut  func(in *RenderInput)
	}{
		{"duplicate mount name", func(in *RenderInput) {
			in.Mounts = append(in.Mounts, MountSpec{Name: "docs", Path: "/srv/other"})
		}},
		{"empty mount name", func(in *RenderInput) { in.Mounts[0].Name = "" }},
		{"dot segment name", func(in *RenderInput) { in.Mounts[0].Name = "." }},
		{"dot-dot segment name", func(in *RenderInput) { in.Mounts[0].Name = ".." }},
		{"separator in name", func(in *RenderInput) { in.Mounts[0].Name = "a/b" }},
		{"space in name", func(in *RenderInput) { in.Mounts[0].Name = "my docs" }},
		{"percent in name", func(in *RenderInput) { in.Mounts[0].Name = "a%20b" }},
		{"query in name", func(in *RenderInput) { in.Mounts[0].Name = "docs?v=1" }},
		{"fragment in name", func(in *RenderInput) { in.Mounts[0].Name = "docs#1" }},
		{"mux wildcard in name", func(in *RenderInput) { in.Mounts[0].Name = "{docs}" }},
		{"backslash in name", func(in *RenderInput) { in.Mounts[0].Name = `a\b` }},
		{"flag-shaped name", func(in *RenderInput) { in.Mounts[0].Name = "-etc" }},
		{"control char in name", func(in *RenderInput) { in.Mounts[0].Name = "docs\x07" }},
		{"overlong name", func(in *RenderInput) { in.Mounts[0].Name = strings.Repeat("n", 129) }},
		{"relative mount path", func(in *RenderInput) { in.Mounts[0].Path = "srv/nas/docs" }},
		{"unclean mount path", func(in *RenderInput) { in.Mounts[0].Path = "/srv/nas//docs" }},
		{"dot-dot in mount path", func(in *RenderInput) { in.Mounts[0].Path = "/srv/nas/../etc" }},
		{"root mount path", func(in *RenderInput) { in.Mounts[0].Path = "/" }},
		{"NUL in mount path", func(in *RenderInput) { in.Mounts[0].Path = "/srv/nas/\x00docs" }},
		{"percent in mount path", func(in *RenderInput) { in.Mounts[0].Path = "/srv/nas/100%" }},
		{"comment char in mount path", func(in *RenderInput) { in.Mounts[0].Path = "/srv/nas/docs#1" }},
		{"line structure in mount path", func(in *RenderInput) { in.Mounts[0].Path = "/srv/nas/docs\n/etc" }},
		{"leading space in mount path", func(in *RenderInput) { in.Mounts[0].Path = " /srv/nas/docs" }},
		{"trailing space in mount path", func(in *RenderInput) { in.Mounts[0].Path = "/srv/nas/docs " }},
		{"empty authorization rows", func(in *RenderInput) { in.Mounts[0].Access = nil }},
		{"empty endpoint address", func(in *RenderInput) { in.Endpoint.Address = "" }},
		{"whitespace endpoint address", func(in *RenderInput) { in.Endpoint.Address = "127.0.0.1 8442" }},
		{"flag-shaped endpoint address", func(in *RenderInput) { in.Endpoint.Address = "-interface" }},
		{"overlong endpoint address", func(in *RenderInput) { in.Endpoint.Address = strings.Repeat("a", 254) }},
		{"port zero", func(in *RenderInput) { in.Endpoint.Port = 0 }},
		{"port above range", func(in *RenderInput) { in.Endpoint.Port = 65536 }},
		{"negative port", func(in *RenderInput) { in.Endpoint.Port = -1 }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in := base()
			tc.mut(&in)
			_, err := Render(in)
			if err == nil {
				t.Fatal("render accepted an illegal shape")
			}
			if !errs.Is(err, errs.CodeSchemaInvalid) {
				t.Fatalf("refusal is not typed SCHEMA_INVALID: %v", err)
			}
		})
	}
}

// TestRenderRefusesUntrustedNonLoopbackExposure(naslo-klu ①):渲染器
// 不发明暴露面——非 loopback 字面端点(含 0.0.0.0/主机名)携带 mount 而无
// 装配层可信声明 = typed 422(原则 7:能力不完整就拒绝;与 SMB
// PermFaceFrom 零授权 typed 拒绝对称)。
func TestRenderRefusesUntrustedNonLoopbackExposure(t *testing.T) {
	rows := []PrincipalAccess{{Principal: "alice", Access: rights.DisplayReadWrite}}
	mk := func(addr string, trusted bool) RenderInput {
		return RenderInput{Endpoint: Endpoint{Address: addr, Port: 8442, Trusted: trusted},
			Mounts: []MountSpec{{Name: "docs", Path: "/srv/nas/docs", Access: rows}}}
	}
	for _, tc := range []struct {
		name    string
		in      RenderInput
		wantOK  bool
		wantErr bool
	}{
		{"unspecified address without declaration refuses", mk("0.0.0.0", false), false, true},
		{"unspecified IPv6 without declaration refuses", mk("::", false), false, true},
		{"concrete non-loopback without declaration refuses", mk("192.168.1.10", false), false, true},
		{"hostname without declaration refuses (non-literal is never loopback)", mk("nas.local", false), false, true},
		{"unspecified address with declaration renders", mk("0.0.0.0", true), true, false},
		{"concrete non-loopback with declaration renders", mk("192.168.1.10", true), true, false},
		{"loopback needs no declaration", mk("127.0.0.1", false), true, false},
		{"IPv6 loopback needs no declaration", mk("::1", false), true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Render(tc.in)
			if tc.wantErr {
				if err == nil {
					t.Fatal("render exposed a mount to a non-loopback endpoint without the assembly's trust declaration (unauthenticated reachability)")
				}
				if !errs.Is(err, errs.CodeSchemaInvalid) {
					t.Fatalf("refusal is not typed SCHEMA_INVALID: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("render refused a declared/loopback shape: %v", err)
			}
		})
	}
	// 空 plan(零 mount = 零暴露)无需声明。
	if _, err := Render(RenderInput{Endpoint: Endpoint{Address: "0.0.0.0", Port: 8442}}); err != nil {
		t.Fatalf("an empty plan exposes nothing: %v", err)
	}
}

// TestRenderAcceptsDocumentedAlphabet:字母表内的合法数据必须通过——
// 非 ASCII mount 名(本地化公开名)是合法数据,路径内空格是合法路径字节。
func TestRenderAcceptsDocumentedAlphabet(t *testing.T) {
	in := RenderInput{
		Endpoint: Endpoint{Address: "::1", Port: 8443},
		Mounts: []MountSpec{
			{Name: "影视库_2024", Path: "/srv/nas/媒体库",
				Access: []PrincipalAccess{{Principal: "alice", Access: rights.DisplayReadWrite}}},
			{Name: "a.B-c_d", Path: "/srv/nas/团队 文档", ReadOnly: true,
				Access: []PrincipalAccess{{Principal: "张三", Access: rights.DisplayReadOnly}}},
			{Name: "docs2", Path: "/srv/nas/docs (v2)",
				Access: []PrincipalAccess{{Principal: "alice", Access: rights.DisplayReadWrite}}},
		},
	}
	art, err := Render(in)
	if err != nil {
		t.Fatalf("render refused documented-alphabet data: %v", err)
	}
	for _, want := range []string{
		"mount 影视库_2024 -> /srv/nas/媒体库 (read-only=no)",
		"mount a.B-c_d -> /srv/nas/团队 文档 (read-only=yes)",
		"mount docs2 -> /srv/nas/docs (v2) (read-only=no)",
	} {
		if !strings.Contains(art.Body, want+"\n") {
			t.Fatalf("body missing line %q:\n%s", want, art.Body)
		}
	}
}

// TestRenderRefusesBrokenAuthorizationFaces(naslo-klu ②):授权行集的
// 准入门——空集/全 NONE+DENY/重复/矛盾/坏主体名/词汇外值,全部 typed 422
// (照 PermFaceFrom 的零授权 typed 拒绝;fail-open 纪律:渲染一个无准
// 入门或无人可用的 mount 都不成立)。
func TestRenderRefusesBrokenAuthorizationFaces(t *testing.T) {
	base := func(rows []PrincipalAccess) RenderInput {
		return RenderInput{
			Endpoint: Endpoint{Address: "127.0.0.1", Port: 8442},
			Mounts:   []MountSpec{{Name: "docs", Path: "/srv/nas/docs", Access: rows}},
		}
	}
	cases := []struct {
		name string
		rows []PrincipalAccess
	}{
		{"no rows", nil},
		{"all NONE", []PrincipalAccess{{Principal: "alice", Access: rights.DisplayNone}}},
		{"all DENY", []PrincipalAccess{{Principal: "alice", Access: rights.DisplayDeny}}},
		{"NONE and DENY mixture", []PrincipalAccess{
			{Principal: "alice", Access: rights.DisplayNone},
			{Principal: "bob", Access: rights.DisplayDeny}}},
		{"duplicate identical row", []PrincipalAccess{
			{Principal: "alice", Access: rights.DisplayReadWrite},
			{Principal: "alice", Access: rights.DisplayReadWrite}}},
		{"contradictory rows", []PrincipalAccess{
			{Principal: "alice", Access: rights.DisplayReadWrite},
			{Principal: "alice", Access: rights.DisplayReadOnly}}},
		{"empty principal", []PrincipalAccess{{Principal: "", Access: rights.DisplayReadWrite}}},
		{"whitespace principal", []PrincipalAccess{{Principal: "a b", Access: rights.DisplayReadWrite}}},
		{"control char principal", []PrincipalAccess{{Principal: "a\x07b", Access: rights.DisplayReadWrite}}},
		{"vocabulary-external access", []PrincipalAccess{{Principal: "alice", Access: rights.DisplayPermission("ADMIN")}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Render(base(tc.rows))
			if err == nil {
				t.Fatal("render accepted a broken authorization face")
			}
			if !errs.Is(err, errs.CodeSchemaInvalid) {
				t.Fatalf("refusal is not typed SCHEMA_INVALID: %v", err)
			}
		})
	}
}

// TestRenderAuthorizationRowsSortToPrincipalOrder:行发射按主体字节序,
// 与输入行序无关(确定性字节;digest 是代际身份)。
func TestRenderAuthorizationRowsSortToPrincipalOrder(t *testing.T) {
	a, err := Render(RenderInput{
		Endpoint: Endpoint{Address: "127.0.0.1", Port: 8442},
		Mounts: []MountSpec{{Name: "docs", Path: "/srv/nas/docs",
			Access: []PrincipalAccess{
				{Principal: "zoe", Access: rights.DisplayReadOnly},
				{Principal: "alice", Access: rights.DisplayReadWrite},
				{Principal: "mallory", Access: rights.DisplayDeny},
			}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	b, err := Render(RenderInput{
		Endpoint: Endpoint{Address: "127.0.0.1", Port: 8442},
		Mounts: []MountSpec{{Name: "docs", Path: "/srv/nas/docs",
			Access: []PrincipalAccess{
				{Principal: "mallory", Access: rights.DisplayDeny},
				{Principal: "alice", Access: rights.DisplayReadWrite},
				{Principal: "zoe", Access: rights.DisplayReadOnly},
			}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if a.Body != b.Body || a.Digest != b.Digest {
		t.Fatalf("row order changed the bytes:\n%s\nvs\n%s", a.Body, b.Body)
	}
	want := "authz docs alice RW\nauthz docs mallory DENY\nauthz docs zoe RO\n"
	if !strings.Contains(a.Body, want) {
		t.Fatalf("rows not in principal byte order:\n%s", a.Body)
	}
}
