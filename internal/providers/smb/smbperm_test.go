package smb

// SMB 权限面测试族(naslo-f7k.4):映射矩阵逐格钉、typed 拒绝逐例钉、
// 四态+自定义 ACL 呈现词汇钉、渲染↔解析 digest 全等(文件解析路径;
// testparm 输出路径由 observer_test 的真 fixture 钉)。

import (
	"strings"
	"testing"

	"naslo/internal/domain/identity/rights"
	"naslo/internal/errs"
)

func rows(rw, ro, deny []string) []PrincipalAccess {
	var out []PrincipalAccess
	for _, n := range rw {
		out = append(out, PrincipalAccess{Username: n, Access: rights.AccessReadWrite})
	}
	for _, n := range ro {
		out = append(out, PrincipalAccess{Username: n, Access: rights.AccessReadOnly})
	}
	for _, n := range deny {
		out = append(out, PrincipalAccess{Username: n, Access: rights.AccessDeny})
	}
	return out
}

func TestPermFaceFromMatrix(t *testing.T) {
	face, err := PermFaceFrom(rows([]string{"kong", "writer"}, []string{"reader"}, []string{"denier"}), false)
	if err != nil {
		t.Fatal(err)
	}
	// RW∪RO 进 valid users;DENY 只进 invalid users(不进 valid users——
	// 不依赖 Samba 的 invalid-over-valid 优先级做正确性);写能力只在
	// write list。列表确定性序。
	if got, want := strings.Join(face.ValidUsers, ","), "kong,reader,writer"; got != want {
		t.Fatalf("valid users = %q, want %q", got, want)
	}
	if got, want := strings.Join(face.WriteList, ","), "kong,writer"; got != want {
		t.Fatalf("write list = %q, want %q", got, want)
	}
	if got, want := strings.Join(face.InvalidUsers, ","), "denier"; got != want {
		t.Fatalf("invalid users = %q, want %q", got, want)
	}

	// 入口级只读:write list 整体抑制,valid users 原样(读照常)。
	ro, err := PermFaceFrom(rows([]string{"kong"}, nil, nil), true)
	if err != nil {
		t.Fatal(err)
	}
	if len(ro.WriteList) != 0 {
		t.Fatalf("entry-readonly must suppress the write list, got %v", ro.WriteList)
	}
	if strings.Join(ro.ValidUsers, ",") != "kong" {
		t.Fatalf("entry-readonly valid users = %v, want [kong]", ro.ValidUsers)
	}
}

func TestPermFaceFromRefusals(t *testing.T) {
	cases := []struct {
		name  string
		rows  []PrincipalAccess
		ro    bool
		inErr string
	}{
		{"no rows at all", nil, false, "no authorization rows"},
		{"every row deny", rows(nil, nil, []string{"kong"}), false, "no valid users"},
		{"duplicate row same value", []PrincipalAccess{
			{Username: "kong", Access: rights.AccessReadWrite},
			{Username: "kong", Access: rights.AccessReadWrite}}, false, "duplicate"},
		{"contradictory rows", []PrincipalAccess{
			{Username: "kong", Access: rights.AccessReadWrite},
			{Username: "kong", Access: rights.AccessDeny}}, false, "contradictory"},
		{"group prefix plus", []PrincipalAccess{
			{Username: "+media", Access: rights.AccessReadWrite}}, false, "group prefix"},
		{"group prefix at", []PrincipalAccess{
			{Username: "@media", Access: rights.AccessReadOnly}}, false, "group prefix"},
		{"bad username", []PrincipalAccess{
			{Username: "bad user", Access: rights.AccessReadWrite}}, false, "bad user"},
		{"out of vocabulary", []PrincipalAccess{
			{Username: "kong", Access: rights.ProductAccess("FULL")}}, false, "RW/RO/DENY"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := PermFaceFrom(c.rows, c.ro)
			if err == nil {
				t.Fatal("refusal expected")
			}
			if !errs.Is(err, errs.CodeSchemaInvalid) {
				t.Fatalf("refusal must be typed SCHEMA_INVALID, got %v", err)
			}
			if !strings.Contains(err.Error(), c.inErr) {
				t.Fatalf("refusal %q must name the cause %q", err, c.inErr)
			}
		})
	}
}

// TestViewAccessVocabulary:四态投影 + 自定义 ACL 标注(§6.1 呈现纪律)。
// 未授权(NONE)与显式 deny(DENY)是两个不同的呈现值——投影层永不把
// "没授权"渲染成"被拒绝",也不反向。
func TestViewAccessVocabulary(t *testing.T) {
	face, err := PermFaceFrom(rows([]string{"writer"}, []string{"reader"}, []string{"denier"}), false)
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		user  string
		want  rights.DisplayPermission
		cust  bool
		isACL string
	}{
		{"writer", rights.DisplayReadWrite, false, string(ACLNative)},
		{"reader", rights.DisplayReadOnly, false, string(ACLNative)},
		{"denier", rights.DisplayDeny, false, string(ACLNative)},
		{"stranger", rights.DisplayNone, false, string(ACLNative)},
		// WINDOWS_ACL:NT ACL 是文件级权威,产品三值只是 share 级事实——
		// 呈现必须带"高级/自定义"标注(§6.1 不能无损映射的 ACL 如实呈现)。
		{"writer", rights.DisplayReadWrite, true, string(ACLWindowsACL)},
		{"stranger", rights.DisplayNone, true, string(ACLWindowsACL)},
		// 观察端认不出的三元组(deriveACLMode 的 CUSTOM)同样标注。
		{"writer", rights.DisplayReadWrite, true, "CUSTOM"},
	}
	for _, c := range cases {
		got := ViewAccess(c.user, face, c.isACL)
		if got.Access != c.want {
			t.Fatalf("ViewAccess(%q, acl=%s) = %s, want %s", c.user, c.isACL, got.Access, c.want)
		}
		if got.CustomACL != c.cust {
			t.Fatalf("ViewAccess(%q, acl=%s).CustomACL = %v, want %v", c.user, c.isACL, got.CustomACL, c.cust)
		}
	}
}

// TestViewAccessEntryReadOnly:入口只读下面投影 RO(写能力在面上不存在,
// 不是产品层的转述)。
func TestViewAccessEntryReadOnly(t *testing.T) {
	face, err := PermFaceFrom(rows([]string{"kong"}, nil, nil), true)
	if err != nil {
		t.Fatal(err)
	}
	if got := ViewAccess("kong", face, string(ACLNative)); got.Access != rights.DisplayReadOnly {
		t.Fatalf("entry-readonly RW row projects %s, want RO", got.Access)
	}
}

// TestPermFaceDigestRoundTrip:渲染 → 文件解析 → 观察核重发射 → digest
// 与渲染产物全等(权限面参数在字节身份里,按构造可比)。
func TestPermFaceDigestRoundTrip(t *testing.T) {
	in := RenderInput{
		InstanceUID: testInstanceUID,
		Shares: []ShareSpec{
			{Name: "媒体", Path: "/srv/nas/media", Visible: true, ACLMode: ACLNative,
				Access: rows([]string{"kong"}, []string{"reader"}, []string{"denier"})},
			{Name: "档案", Path: "/srv/nas/arch", Visible: true, ReadOnly: true, ACLMode: ACLPOSIXPortable,
				Access: rows([]string{"kong"}, nil, nil)},
		},
		Endpoints:         []Endpoint{{Address: "127.0.0.1", Port: 445}},
		RequireEncryption: true,
	}
	art, err := Render(in)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := parseConfig(art.Body)
	if err != nil {
		t.Fatal(err)
	}
	if got := digestOf(observedManagedBody(parsed, testInstanceUID)); got != art.Digest {
		t.Fatalf("file-parse re-emission digest %s != rendered %s", got, art.Digest)
	}
	// 渲染语法健全:三条参数行都在产物里、DENY 不在 valid users。
	for _, want := range []string{
		"  valid users = kong reader\n", "  write list = kong\n",
		"  invalid users = denier\n",
	} {
		if !strings.Contains(art.Body, want) {
			t.Fatalf("artifact missing %q:\n%s", want, art.Body)
		}
	}
	// DENY 不在 valid users:用解析后的参数判定(子串 Contains 会踩
	// "invalid users" 的假阳性)。
	media, ok := parsed.Share("媒体")
	if !ok {
		t.Fatal("share 媒体 not found in own artifact")
	}
	if media["valid users"] != "kong reader" {
		t.Fatalf("valid users = %q, want %q", media["valid users"], "kong reader")
	}
}
