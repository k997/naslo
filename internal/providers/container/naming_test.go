package container

import (
	"regexp"
	"strings"
	"testing"
)

// Deterministic derivation: the same internal ID always re-derives the
// same external name (re-drives, observations and the parked ledger all
// see ONE project).
func TestProjectNameDeterministic(t *testing.T) {
	for _, id := range []string{"app-alpha", "App:Beta/42", "with space", "ünïcode", "a"} {
		if got, want := ProjectName(id), ProjectName(id); got != want {
			t.Fatalf("ProjectName(%q) not deterministic: %q vs %q", id, got, want)
		}
	}
}

// Golden vectors pin the hash INPUT (验收:哈希输入钉死): sha256 over
// "naslo:container:v1\n" + appID, lowercase hex, first 16 characters,
// "nas-" prefix. Any change to tag, separator, algorithm, slice length or
// encoding breaks these vectors — the derivation is a reviewed change.
func TestProjectNameGoldenVectors(t *testing.T) {
	cases := []struct{ appID, want string }{
		{"app-alpha", "nas-f52bcbb404f1c05f"},
		{"", "nas-97a730eb53840441"},
		{"app:Alpha/42", "nas-0dc1add11a7a17be"},
	}
	for _, c := range cases {
		if got := ProjectName(c.appID); got != c.want {
			t.Errorf("ProjectName(%q) = %q, want %q", c.appID, got, c.want)
		}
	}
}

// Totality and legality: EVERY internal ID derives a name that passes the
// engine-facing grammar pinned in argv.go — the ID alphabet never leaks.
func TestProjectNameAlwaysLegal(t *testing.T) {
	ids := []string{"", "A", "UPPER", "has space", "colon:sep", "uni-çode",
		strings.Repeat("x", 256), "a/b/c", "点"}
	for _, id := range ids {
		name := ProjectName(id)
		if !IsProjectName(name) {
			t.Fatalf("ProjectName(%q) = %q fails the pinned project grammar", id, name)
		}
	}
}

// Injective in practice: distinct internal IDs derive distinct names (the
// 64-bit headroom of the pinned 16-hex slice).
func TestProjectNameDistinctForDistinctIDs(t *testing.T) {
	const n = 2000
	seen := map[string]string{}
	for i := 0; i < n; i++ {
		id := "naslo-6xx/app-" + string(rune('a'+i%26)) + itoa(i)
		name := ProjectName(id)
		if prev, dup := seen[name]; dup && prev != id {
			t.Fatalf("collision: %q and %q both derive %q", prev, id, name)
		}
		seen[name] = id
	}
}

func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	var b []byte
	for i > 0 {
		b = append([]byte{byte('0' + i%10)}, b...)
		i /= 10
	}
	return string(b)
}

func TestValidAppID(t *testing.T) {
	good := []string{"a", "app:Alpha/42", strings.Repeat("x", 256)}
	bad := []string{"", "x\x00y", strings.Repeat("x", 257)}
	for _, id := range good {
		if !validAppID(id) {
			t.Errorf("validAppID(%q…) = false, want true", id[:min(8, len(id))])
		}
	}
	for _, id := range bad {
		if validAppID(id) {
			t.Errorf("validAppID(%q…) = true, want false", id[:min(8, len(id))])
		}
	}
}

func TestProjectNamePatternShape(t *testing.T) {
	re := regexp.MustCompile(`^nas-[0-9a-f]{16}$`)
	if ProjectNamePattern.String() != re.String() {
		t.Fatalf("ProjectNamePattern = %q, want %q", ProjectNamePattern.String(), re.String())
	}
	for _, s := range []string{"nas-0000000000000000", ProjectName("x")} {
		if !IsProjectName(s) {
			t.Errorf("IsProjectName(%q) = false", s)
		}
	}
	for _, s := range []string{"", "nas-", "nas-0", "nas-000000000000000g",
		"NAS-0000000000000000", "nas-00000000000000000", "app-0000000000000000",
		"nas-0000000000000000-extra"} {
		if IsProjectName(s) {
			t.Errorf("IsProjectName(%q) = true, want false", s)
		}
	}
}

// TestRecordedProjectNameGrammar 钉第二寻址词形(naslo-q8s4p):已接管
// 导入实例的记录原项目名与派生名共享 argv 词表;词法 = 引擎锚 label 同一
// 文法(observe.go composeProjectAnchor),形状层之外,值来源钉在 provider
// 缝的 registry 记录(Spec.ProjectOverride,provider_test 侧另有接缝钉)。
func TestRecordedProjectNameGrammar(t *testing.T) {
	legal := []string{
		"tunnelproj", "userstack", "a", "a-b_c9",
		"nas-0123456789abcdef", // 派生形状也自然落在记录文法内(两词形并存)
		strings.Repeat("a", 255),
	}
	for _, name := range legal {
		if !IsRecordedProjectName(name) {
			t.Errorf("recorded grammar refused %q", name)
		}
		if !IsAddressingProjectName(name) {
			t.Errorf("addressing set refused %q", name)
		}
	}
	illegal := []string{
		"", "-lead", ".dot", "has.dot", "has,comma", "Upper", "has space",
		"a_b_c" + strings.Repeat("d", 252) + "ee", // 256 字节越预算
		"proj\nname", "proj\x00name",
	}
	for _, name := range illegal {
		if IsRecordedProjectName(name) {
			t.Errorf("recorded grammar accepted %q", name)
		}
		if IsAddressingProjectName(name) {
			t.Errorf("addressing set accepted %q", name)
		}
	}
	// 派生词形钉在原词表上(不被第二词形吞并漂移)。
	if !IsAddressingProjectName(ProjectName("app:Alpha/42")) {
		t.Error("addressing set refused the derived name")
	}
	if ProjectNamePattern.String() != `^nas-[0-9a-f]{16}$` {
		t.Fatalf("derived pattern drifted: %q", ProjectNamePattern.String())
	}
}
