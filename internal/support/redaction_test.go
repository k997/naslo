package support

// redaction_test.go — 结构性无 raw 通道钉测(identity-security.md §5
// 第 2 条;旧仓 supportbundle_test.go 的「遍历 level 断言 raw 永不出现」
// 手法照抄,配 §3 秘密卫生的阳性对照思路:先证明扫描器读的是真字节)。

import (
	"strings"
	"testing"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
)

const (
	rawPathFixture = "/home/alice/secret/notes.txt"
	rawIP4Fixture  = "192.168.10.57"
	rawIP6Fixture  = "2001:db8:85a3:0:0:8a2e:370:7334"
	rawNameFixture = "alice"
)

func TestRedactedFieldFormsPerLevel(t *testing.T) {
	p := RedactPath(rawPathFixture)
	if got := p.Form(LevelBasic); got != "<path>" {
		t.Errorf("path basic form = %q, want <path>", got)
	}
	if got := p.Form(LevelAdmin); got != "notes.txt" {
		t.Errorf("path admin form = %q, want basename notes.txt", got)
	}
	// 未知档位 fail-closed 走最粗的 BASIC。
	if got := p.Form(Level("chaos")); got != "<path>" {
		t.Errorf("unknown level must fall back to basic, got %q", got)
	}

	root := RedactPath("/")
	if got := root.Form(LevelAdmin); got != "<path>" {
		t.Errorf("root path admin form = %q, want <path>", got)
	}
}

func TestRedactNameLengthShape(t *testing.T) {
	n := RedactName(rawNameFixture)
	for _, level := range []Level{LevelBasic, LevelAdmin} {
		if strings.Contains(n.Form(level), rawNameFixture) {
			t.Fatalf("level %s leaks the raw name", level)
		}
	}
	if got := n.Form(LevelAdmin); got != "<name:5>" {
		t.Errorf("name admin form = %q, want <name:5>", got)
	}
	if got := n.Form(LevelBasic); got != "<name>" {
		t.Errorf("name basic form = %q, want <name>", got)
	}
}

func TestRedactIPSubnetMasks(t *testing.T) {
	v4 := RedactIP(rawIP4Fixture)
	if got := v4.Form(LevelAdmin); got != "192.168.10.0/24" {
		t.Errorf("v4 admin form = %q, want 192.168.10.0/24", got)
	}
	v6 := RedactIP(rawIP6Fixture)
	if got := v6.Form(LevelAdmin); got != "2001:db8:85a3::/64" {
		t.Errorf("v6 admin form = %q, want 2001:db8:85a3::/64", got)
	}
	bad := RedactIP("not-an-ip")
	for _, level := range []Level{LevelBasic, LevelAdmin} {
		if got := bad.Form(level); got != "<ip>" {
			t.Errorf("unparseable IP at %s = %q, want <ip> (fail-closed)", level, got)
		}
	}
	zoned := RedactIP("fe80::1%eth0")
	if got := zoned.Form(LevelAdmin); strings.Contains(got, "eth0") {
		t.Errorf("zoned address leaks interface name: %q", got)
	}
}

// TestStructuralNoRawChannel 是本层的钉:两类 IP、路径、名字四种 raw
// 事实进 RedactedField 后,遍历两个档位,序列化产物里 raw 永不出现。
func TestStructuralNoRawChannel(t *testing.T) {
	content := Content{
		"path":     RedactPath(rawPathFixture),
		"peer":     RedactIP(rawIP4Fixture),
		"peer6":    RedactIP(rawIP6Fixture),
		"owner":    RedactName(rawNameFixture),
		"version":  "1.2.3",
		"nested":   Content{"deeper": []any{RedactPath(rawPathFixture)}},
		"peers":    []string{"srv-1", "srv-2"},
		"empty":    "",
		"counting": int64(42),
	}
	for _, level := range []Level{LevelBasic, LevelAdmin} {
		rendered, err := content.render(level)
		if err != nil {
			t.Fatalf("level %s: render: %v", level, err)
		}
		blob, err := canonicalOf(rendered)
		if err != nil {
			t.Fatalf("level %s: encode: %v", level, err)
		}
		// 阳性对照:扫描器必须在同一产物里找到故意留下的明文哨兵
		// ——找不到的扫描器,其「干净」判决无效(identity-security.md
		// §3 手法)。
		if !strings.Contains(blob, "srv-1") {
			t.Fatalf("level %s: scanner reads no real bytes (sentinel missing)", level)
		}
		for _, raw := range []string{rawPathFixture, rawIP4Fixture, rawIP6Fixture, rawNameFixture} {
			if strings.Contains(blob, raw) {
				t.Errorf("level %s: serialized content leaks raw %q", level, raw)
			}
		}
	}
	// 两档位的既定差:ADMIN 见 basename,BASIC 不见。
	basic, _ := content.render(LevelBasic)
	admin, _ := content.render(LevelAdmin)
	if basic["path"].(string) != "<path>" {
		t.Errorf("basic path = %v", basic["path"])
	}
	if admin["path"].(string) != "notes.txt" {
		t.Errorf("admin path = %v", admin["path"])
	}
}

func TestContentRenderRejectsIllegalTypes(t *testing.T) {
	content := Content{"bad": map[string]string{"oops": "yes"}}
	_, err := content.render(LevelBasic)
	if !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("illegal value type err = %v, want typed INTERNAL", err)
	}
	if strings.Contains(err.Error(), "yes") {
		t.Fatal("render refusal message carries the value; it must not")
	}
}

// canonicalOf 以包内视图渲染纯值树为字节串(测试用)。
func canonicalOf(v any) (string, error) {
	b, err := jsonx.CanonicalJSON(v)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func TestLevelVocabulary(t *testing.T) {
	if !LevelBasic.Valid() || !LevelAdmin.Valid() {
		t.Fatal("basic/admin must be valid levels")
	}
	if Level("root").Valid() || Level("").Valid() {
		t.Fatal("unknown levels must be invalid (closed vocabulary)")
	}
}
