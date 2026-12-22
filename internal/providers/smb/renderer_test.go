package smb

// 渲染器测试族(naslo-f7k.2 验收一:拒绝矩阵 + 合法形状逐例字节钉)。
//
// 两条纪律贯穿全文件:
//   - 每个非法形状都是 typed 拒绝(errs.CodeSchemaInvalid),不是清洗后
//     静默通过,也不是 untyped 错误;
//   - 每个合法形状的输出用逐字节 golden 钉死(同输入恒同字节,注入测试
//     逐字符钉):期望字节是测试文件里的字面量,不来自实现输出。

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"

	"naslo/internal/domain/identity/rights"
	"naslo/internal/errs"
)

// testInstanceUID 是测试输入的稳定实例 ID(pin- 前缀 + 22 字符 = 26,
// 登记面铸造形状;渲染输入必填,naslo-lim.2)。
const testInstanceUID = "pin-test000000000000000aaa"

func canonicalInput() RenderInput {
	return RenderInput{
		InstanceUID: testInstanceUID,
		Shares: []ShareSpec{
			// f7k.4 权限面:canonical 载一份三态行集(rw/ro/deny),golden
			// 逐字节钉 valid users/write list/invalid users 三行;
			// 文档 共享 带入口级 ReadOnly + RW 行——钉 write list 抑制。
			{Name: "影视库", Path: "/srv/nas/影视库", Visible: true, ReadOnly: false, ACLMode: ACLNative,
				Access: []PrincipalAccess{
					{Username: "kong", Access: rights.AccessReadWrite},
					{Username: "reader", Access: rights.AccessReadOnly},
					{Username: "denier", Access: rights.AccessDeny},
				}},
			{Name: "文档 共享", Path: "/srv/nas/团队 文档", Visible: false, ReadOnly: true, ACLMode: ACLWindowsACL,
				Access: []PrincipalAccess{
					{Username: "kong", Access: rights.AccessReadWrite},
				}},
		},
		Endpoints:         []Endpoint{{Address: "127.0.0.1", Port: 445}},
		RequireEncryption: true,
	}
}

// goldenBody 是 canonicalInput 的逐字节期望输出。这份字面量是规格:渲染
// 改动一个字节,此测试红(§5.2 确定性字节输出)。
const goldenBody = `# Managed by naslo (smb provider). Do not edit: NAS-owned fragment. instance pin-test000000000000000aaa
[global]
  server min protocol = SMB2
  server max protocol = SMB3
  # No guest/anonymous access and no authentication fallback.
  map to guest = never
  guest ok = no
  null passwords = no
  # No auto-generated shares: printer and usershare auto-shares stay off.
  load printers = no
  printing = bsd
  printcap name = /dev/null
  disable spoolss = yes
  usershare allow guests = no
  usershare max shares = 0
  # No includes, scripts, or copy hooks: this fragment is the whole NAS-owned config.
  # Transport encryption is mandatory on the exposed entries.
  smb encrypt = required
  # Explicit listener set: no silent wildcard (endpoint admission is the declaration).
  interfaces = 127.0.0.1/445
  bind interfaces only = yes
  smb ports = 445
[影视库]
  path = /srv/nas/影视库
  read only = yes
  guest ok = no
  browsable = yes
  veto files = /.naslo-*/
  valid users = kong reader
  write list = kong
  invalid users = denier
  # ACL mode NATIVE: kernel-enforced POSIX permissions are the authority.
  nt acl support = yes
  acl_xattr:ignore system acls = no
  acl map full control = yes
[文档 共享]
  path = /srv/nas/团队 文档
  read only = yes
  guest ok = no
  browsable = no
  veto files = /.naslo-*/
  valid users = kong
  # ACL mode WINDOWS_ACL: Windows NT ACLs stored in xattrs are the authority.
  nt acl support = yes
  acl_xattr:ignore system acls = yes
  acl map full control = no
`

const goldenDigest = "b4f6fc16d5706858807dc8e6536a9784ae1af95efcce9a54b8d5e28506f02849"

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

func TestRenderSectionOrderIndependentOfInputOrder(t *testing.T) {
	in := canonicalInput()
	reversed := in
	reversed.Shares = []ShareSpec{in.Shares[1], in.Shares[0]}
	reversed.Endpoints = []Endpoint{{Address: "192.168.77.11", Port: 1445}, {Address: "127.0.0.1", Port: 445}}
	a, err := Render(in)
	if err != nil {
		t.Fatal(err)
	}
	b, err := Render(reversed)
	if err != nil {
		t.Fatal(err)
	}
	// Share order is pinned by name; endpoints are sorted by value.
	if strings.Index(a.Body, "[影视库]") > strings.Index(a.Body, "[文档 共享]") {
		t.Error("shares not rendered in name order")
	}
	if want := "interfaces = 127.0.0.1/445 192.168.77.11/1445"; !strings.Contains(b.Body, want) {
		t.Errorf("endpoints not sorted/deduped in the interfaces value, want %q in:\n%s", want, b.Body)
	}
}

// TestRenderRejectionMatrix 是验收一的拒绝矩阵:结构字符与注入形状逐例
// typed 拒绝(422 SCHEMA_INVALID),不是转义绕过、不是静默清洗、不是
// untyped 错误。每条都是最小变异(只动被攻击的字段)。
func TestRenderRejectionMatrix(t *testing.T) {
	longName := strings.Repeat("a", 129)
	longPath := "/srv/" + strings.Repeat("p", 4096)
	cases := []struct {
		name   string
		mutate func(*RenderInput)
	}{
		// --- 名称:段落边界 / 行结构 / 注释 / 宏 注入 ---
		{"name empty", func(in *RenderInput) { in.Shares[0].Name = "" }},
		{"name close bracket", func(in *RenderInput) { in.Shares[0].Name = "Media] [evil" }},
		{"name open bracket", func(in *RenderInput) { in.Shares[0].Name = "Media[evil" }},
		{"name newline section injection", func(in *RenderInput) {
			in.Shares[0].Name = "Media\n[evil]\n  path = /etc"
		}},
		{"name CR injection", func(in *RenderInput) { in.Shares[0].Name = "Media\r[evil]" }},
		{"name NUL injection", func(in *RenderInput) { in.Shares[0].Name = "Media\x00evil" }},
		{"name tab injection", func(in *RenderInput) { in.Shares[0].Name = "Media\tevil" }},
		{"name equals directive shape", func(in *RenderInput) { in.Shares[0].Name = "Media=global" }},
		{"name macro percent", func(in *RenderInput) { in.Shares[0].Name = "Media%u" }},
		{"name semicolon comment injection", func(in *RenderInput) { in.Shares[0].Name = "Media; map to guest = bad user" }},
		{"name hash comment injection", func(in *RenderInput) { in.Shares[0].Name = "Media#evil" }},
		{"name leading space", func(in *RenderInput) { in.Shares[0].Name = " Media" }},
		{"name trailing space", func(in *RenderInput) { in.Shares[0].Name = "Media " }},
		{"name global shadow", func(in *RenderInput) { in.Shares[0].Name = "global" }},
		{"name Global shadow case-folded", func(in *RenderInput) { in.Shares[0].Name = "GLOBAL" }},
		{"name leading dash", func(in *RenderInput) { in.Shares[0].Name = "-evil" }},
		{"name over 128 bytes", func(in *RenderInput) { in.Shares[0].Name = longName }},
		{"name control char bell", func(in *RenderInput) { in.Shares[0].Name = "Media\x07" }},
		// --- 路径:行结构 / 宏 / 注释 / 结构字符 / 逃逸 ---
		{"path empty", func(in *RenderInput) { in.Shares[0].Path = "" }},
		{"path relative", func(in *RenderInput) { in.Shares[0].Path = "srv/nas/media" }},
		{"path newline directive injection", func(in *RenderInput) {
			in.Shares[0].Path = "/srv/media\ninclude = /etc/shadow"
		}},
		{"path CR directive injection", func(in *RenderInput) {
			in.Shares[0].Path = "/srv/media\r  smb encrypt = off"
		}},
		{"path NUL", func(in *RenderInput) { in.Shares[0].Path = "/srv/media\x00" }},
		{"path tab", func(in *RenderInput) { in.Shares[0].Path = "/srv/media\tvalue" }},
		{"path semicolon comment injection", func(in *RenderInput) { in.Shares[0].Path = "/srv/media; map to guest = bad user" }},
		{"path hash comment injection", func(in *RenderInput) { in.Shares[0].Path = "/srv/media#evil" }},
		{"path percent macro", func(in *RenderInput) { in.Shares[0].Path = "/srv/%U/media" }},
		{"path close bracket", func(in *RenderInput) { in.Shares[0].Path = "/srv/media]" }},
		{"path open bracket", func(in *RenderInput) { in.Shares[0].Path = "/srv/[media" }},
		{"path dotdot escape", func(in *RenderInput) { in.Shares[0].Path = "/srv/nas/../etc" }},
		{"path unclean double slash", func(in *RenderInput) { in.Shares[0].Path = "/srv//media" }},
		{"path trailing dotdot", func(in *RenderInput) { in.Shares[0].Path = "/srv/media/.." }},
		{"path host root exposure", func(in *RenderInput) { in.Shares[0].Path = "/" }},
		{"path trailing space", func(in *RenderInput) { in.Shares[0].Path = "/srv/media " }},
		{"path over 4096 bytes", func(in *RenderInput) { in.Shares[0].Path = longPath }},
		// --- 输入级:重复名 / ACL 封闭词汇 / 端点形状 ---
		{"duplicate name exact", func(in *RenderInput) { in.Shares = append(in.Shares, in.Shares[0]) }},
		{"duplicate name case-insensitive", func(in *RenderInput) {
			in.Shares = append(in.Shares, ShareSpec{Name: "影视库", Path: "/srv/other", ACLMode: ACLNative,
				Access: []PrincipalAccess{{Username: "kong", Access: rights.AccessReadOnly}}})
		}},
		// --- f7k.4 权限面:零授权不渲染(fail-open 拒绝)/ 行级准入 ---
		{"access rows empty (unbounded share refused)", func(in *RenderInput) { in.Shares[0].Access = nil }},
		{"access rows all deny (no valid users)", func(in *RenderInput) {
			in.Shares[0].Access = []PrincipalAccess{{Username: "kong", Access: rights.AccessDeny}}
		}},
		{"access row duplicate same value", func(in *RenderInput) {
			in.Shares[0].Access = []PrincipalAccess{
				{Username: "kong", Access: rights.AccessReadWrite},
				{Username: "kong", Access: rights.AccessReadWrite},
			}
		}},
		{"access row contradictory rw and deny", func(in *RenderInput) {
			in.Shares[0].Access = []PrincipalAccess{
				{Username: "kong", Access: rights.AccessReadWrite},
				{Username: "kong", Access: rights.AccessDeny},
			}
		}},
		{"access row group prefix plus", func(in *RenderInput) {
			in.Shares[0].Access = []PrincipalAccess{{Username: "+media", Access: rights.AccessReadWrite}}
		}},
		{"access row group prefix at", func(in *RenderInput) {
			in.Shares[0].Access = []PrincipalAccess{{Username: "@media", Access: rights.AccessReadOnly}}
		}},
		{"access row space in username", func(in *RenderInput) {
			in.Shares[0].Access = []PrincipalAccess{{Username: "bad user", Access: rights.AccessReadWrite}}
		}},
		{"access row leading digit username", func(in *RenderInput) {
			in.Shares[0].Access = []PrincipalAccess{{Username: "9user", Access: rights.AccessReadWrite}}
		}},
		{"access row empty username", func(in *RenderInput) {
			in.Shares[0].Access = []PrincipalAccess{{Username: "", Access: rights.AccessReadWrite}}
		}},
		{"access row outside vocabulary", func(in *RenderInput) {
			in.Shares[0].Access = []PrincipalAccess{{Username: "kong", Access: rights.ProductAccess("FULL")}}
		}},
		{"acl mode outside vocabulary", func(in *RenderInput) { in.Shares[0].ACLMode = "SOMETHING" }},
		{"acl mode empty", func(in *RenderInput) { in.Shares[0].ACLMode = "" }},
		{"endpoint port zero", func(in *RenderInput) { in.Endpoints[0].Port = 0 }},
		{"endpoint port over 65535", func(in *RenderInput) { in.Endpoints[0].Port = 70000 }},
		{"endpoint address space", func(in *RenderInput) { in.Endpoints[0].Address = "127.0.0.1 0.0.0.0" }},
		{"endpoint address newline", func(in *RenderInput) { in.Endpoints[0].Address = "127.0.0.1\n[evil]" }},
		{"endpoint address empty", func(in *RenderInput) { in.Endpoints[0].Address = "" }},
		{"endpoint address CIDR shape", func(in *RenderInput) { in.Endpoints[0].Address = "10.0.0.0/8" }},
		// --- naslo-lim.2:实例 UID 必填且形状钉死(无 UID 的产物出示不了
		// 身份证据,渲染不造"无主"配置)---
		{"instance uid empty", func(in *RenderInput) { in.InstanceUID = "" }},
		{"instance uid wrong prefix", func(in *RenderInput) { in.InstanceUID = "shb-test0000000000000000aaa" }},
		{"instance uid wrong length", func(in *RenderInput) { in.InstanceUID = "pin-short" }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			in := canonicalInput()
			c.mutate(&in)
			_, err := Render(in)
			if err == nil {
				t.Fatal("render must refuse this shape")
			}
			if !errs.Is(err, errs.CodeSchemaInvalid) {
				t.Fatalf("refusal must be typed SCHEMA_INVALID, got %v", err)
			}
		})
	}
	if len(cases) < 40 {
		t.Fatalf("rejection matrix shrank to %d cases; keep it ≥ 40", len(cases))
	}
}

// TestRenderLegalShapesPinned:合法形状逐例字节钉。这些形状是渲染器必须
// 支持的合法词汇,输出逐字节钉死——"拒绝过度"与"渲染漂移"同时被钉住。
func TestRenderLegalShapesPinned(t *testing.T) {
	cases := []struct {
		name string
		in   RenderInput
		want string
	}{
		{
			name: "path with spaces renders verbatim inside the value",
			in: RenderInput{InstanceUID: testInstanceUID, Shares: []ShareSpec{
				{Name: "My Media", Path: "/srv/nas/My Media", Visible: true, ACLMode: ACLNative,
					Access: []PrincipalAccess{{Username: "kong", Access: rights.AccessReadWrite}}},
			}},
			want: "[My Media]\n  path = /srv/nas/My Media\n",
		},
		{
			name: "chinese share name and path render verbatim",
			in: RenderInput{InstanceUID: testInstanceUID, Shares: []ShareSpec{
				{Name: "影视库", Path: "/srv/nas/影视库", Visible: true, ACLMode: ACLNative,
					Access: []PrincipalAccess{{Username: "kong", Access: rights.AccessReadWrite}}},
			}},
			want: "[影视库]\n  path = /srv/nas/影视库\n",
		},
		{
			name: "POSIX_PORTABLE acl triple",
			in: RenderInput{InstanceUID: testInstanceUID, Shares: []ShareSpec{
				{Name: "docs", Path: "/srv/nas/docs", Visible: true, ACLMode: ACLPOSIXPortable,
					Access: []PrincipalAccess{{Username: "kong", Access: rights.AccessReadWrite}}},
			}},
			want: "nt acl support = no\n  acl_xattr:ignore system acls = no\n  acl map full control = yes\n",
		},
		{
			name: "guest switch on renders guest ok yes",
			in: RenderInput{InstanceUID: testInstanceUID, Shares: []ShareSpec{
				{Name: "drop", Path: "/srv/nas/drop", Visible: true, GuestOK: true, ACLMode: ACLNative,
					Access: []PrincipalAccess{{Username: "kong", Access: rights.AccessReadWrite}}},
			}},
			want: "  guest ok = yes\n",
		},
		{
			name: "visibility off renders browsable no",
			in: RenderInput{InstanceUID: testInstanceUID, Shares: []ShareSpec{
				{Name: "secret", Path: "/srv/nas/secret", Visible: false, ACLMode: ACLNative,
					Access: []PrincipalAccess{{Username: "kong", Access: rights.AccessReadWrite}}},
			}},
			want: "  browsable = no\n",
		},
		{
			name: "no endpoints renders no interfaces line (the renderer never invents a wildcard)",
			in: RenderInput{InstanceUID: testInstanceUID, Shares: []ShareSpec{
				{Name: "solo", Path: "/srv/nas/solo", Visible: true, ACLMode: ACLNative,
					Access: []PrincipalAccess{{Username: "kong", Access: rights.AccessReadWrite}}},
			}},
			want: "  interfaces", // absent
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			art, err := Render(c.in)
			if err != nil {
				t.Fatalf("legal shape refused: %v", err)
			}
			if c.name == "no endpoints renders no interfaces line (the renderer never invents a wildcard)" {
				if strings.Contains(art.Body, c.want) {
					t.Fatalf("interfaces line leaked into a share-only render:\n%s", art.Body)
				}
				return
			}
			if !strings.Contains(art.Body, c.want) {
				t.Fatalf("pinned bytes missing %q in:\n%s", c.want, art.Body)
			}
		})
	}
}

// TestRenderSelfCheckNoDirectiveLines:渲染产物逐行扫描——任何一行都不
// 得以 include/copy/xcopy/add/delete/rename/config file/hook/! 开头
// (自审:输入永远无法在产物中生成指令行,defense-in-depth)。
func TestRenderSelfCheckNoDirectiveLines(t *testing.T) {
	art, err := Render(canonicalInput())
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(art.Body, "\n") {
		trimmed := strings.ToLower(strings.TrimSpace(line))
		for _, vetoed := range []string{"include", "copy", "xcopy", "add ", "delete ", "rename ", "config file", "hook ", "!"} {
			if strings.HasPrefix(trimmed, vetoed) {
				t.Fatalf("directive-shaped line %q in artifact", line)
			}
		}
	}
}

// TestRenderDisabledShareEmitsAvailableNo(naslo-lzw 启停面):Disabled
// 置位 → 本段发射 available = no(Samba:定义保留、树连接拒绝);可用
// share 不发射参数行(Samba 缺省 available=yes,字节身份与既有 golden
// 逐字兼容)。同时钉启停切换的 digest 事实:同一 share 的
// 启/停两态渲染出不同 digest——启停是配置代际变更,不是无操作。
func TestRenderDisabledShareEmitsAvailableNo(t *testing.T) {
	in := canonicalInput()
	in.Endpoints = nil
	in.RequireEncryption = false
	enabled, err := Render(in)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(enabled.Body, "available") {
		t.Fatalf("enabled share must not emit the available parameter:\n%s", enabled.Body)
	}
	in.Shares[0].Disabled = true
	disabled, err := Render(in)
	if err != nil {
		t.Fatal(err)
	}
	want := "[影视库]\n  path = /srv/nas/影视库\n  read only = yes\n  guest ok = no\n  browsable = yes\n  available = no\n"
	if !strings.Contains(disabled.Body, want) {
		t.Fatalf("disabled share must carry the pinned available=no line:\n%s", disabled.Body)
	}
	if enabled.Digest == disabled.Digest {
		t.Fatal("the enable/disable fact switch must change the rendered digest")
	}
}

// TestRenderStateDirPinsIsolationBlock(naslo-lzw 装配):StateDir 非空 →
// [global] 发射 standalone 角色与受控状态根下的六目录(实例隔离,
// adapters-a.md:79);空 = 整块不发射(既有产物字节不变)。块内路径
// 逐字来自输入(装配层构造),渲染器零加工。
func TestRenderStateDirPinsIsolationBlock(t *testing.T) {
	in := canonicalInput()
	in.Endpoints = nil
	in.RequireEncryption = false
	plain, err := Render(in)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(plain.Body, "server role") || strings.Contains(plain.Body, "lock directory") {
		t.Fatalf("empty StateDir must not emit the isolation block:\n%s", plain.Body)
	}
	in.StateDir = "/data/naslo/smb/state"
	pinned, err := Render(in)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"  server role = standalone server\n",
		"  lock directory = /data/naslo/smb/state/lock\n",
		"  state directory = /data/naslo/smb/state/state\n",
		"  cache directory = /data/naslo/smb/state/cache\n",
		"  pid directory = /data/naslo/smb/state/pid\n",
		"  private dir = /data/naslo/smb/state/private\n",
		"  ncalrpc dir = /data/naslo/smb/state/ncalrpc\n",
	} {
		if !strings.Contains(pinned.Body, want) {
			t.Fatalf("StateDir pin missing %q:\n%s", want, pinned.Body)
		}
	}
}

// TestFragmentDigestMatchesArtifactDigest(naslo-lzw 装配缝):装配层铸
// ExpectedDigest 基线的入口与渲染产物 digest 同构造——同字节同摘要。
func TestFragmentDigestMatchesArtifactDigest(t *testing.T) {
	art, err := Render(canonicalInput())
	if err != nil {
		t.Fatal(err)
	}
	if got := FragmentDigest(art.Body); got != art.Digest {
		t.Fatalf("FragmentDigest = %s, want the artifact digest %s", got, art.Digest)
	}
}
