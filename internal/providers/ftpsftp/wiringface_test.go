package ftpsftp

// wiringface_test.go — naslo-gdd 装配补口的钉测(逐字钉形状,不与并行
// 改动中的既有测试文件共享符号):
//   - UserSpec.Dir 逐行目录(多目录绑定的最小开口):覆盖/缺省/双缺拒绝/
//     逐行路径形状门;既有单目录输入渲染字节不变(金样同判据)。
//   - ViewUsersDump/ViewUsers:读回投影(观察读回侧)——RW/RO/DENY/
//     缺席四态 + 非 NAS 形状 typed 422。
//   - Digest/ValidateUsername/ValidatePublicKeyLine 导出判定面。

import (
	"strings"
	"testing"

	"naslo/internal/domain/identity/rights"
	"naslo/internal/errs"
)

// TestRenderUsersPerRowDir:逐行目录覆盖缺省;缺省目录照旧;两者皆缺
// typed 拒绝(没有目录就没有可兑现的导出承诺)。
func TestRenderUsersPerRowDir(t *testing.T) {
	legacy := UsersInput{
		Dir: "/srv/media",
		Users: []UserSpec{
			{Username: "alu", SecretHash: "$5$salt$hash", Access: rights.AccessReadWrite},
		},
	}
	art, err := RenderUsers(legacy)
	if err != nil {
		t.Fatalf("legacy single-dir input: %v", err)
	}
	if !strings.Contains(art.Body, `"home_dir": "/srv/media"`) {
		t.Fatalf("legacy home_dir missing:\n%s", art.Body)
	}

	perRow := UsersInput{
		Users: []UserSpec{
			{Username: "alu", SecretHash: "$5$salt$hash", Access: rights.AccessReadWrite, Dir: "/srv/media"},
			{Username: "bob", SecretHash: "$5$salt$hash", Access: rights.AccessReadOnly, Dir: "/srv/docs"},
		},
	}
	art, err = RenderUsers(perRow)
	if err != nil {
		t.Fatalf("per-row dirs: %v", err)
	}
	if !strings.Contains(art.Body, `"home_dir": "/srv/docs"`) || !strings.Contains(art.Body, `"home_dir": "/srv/media"`) {
		t.Fatalf("per-row home_dirs missing:\n%s", art.Body)
	}

	_, err = RenderUsers(UsersInput{Users: []UserSpec{
		{Username: "alu", SecretHash: "$5$salt$hash", Access: rights.AccessReadWrite},
	}})
	if !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("no-dir-anywhere err = %v, want SCHEMA_INVALID", err)
	}

	// 逐行路径的形状门(相对路径 = 拒绝)。
	_, err = RenderUsers(UsersInput{Users: []UserSpec{
		{Username: "alu", SecretHash: "$5$salt$hash", Access: rights.AccessReadWrite, Dir: "relative/path"},
	}})
	if !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("relative per-row dir err = %v, want SCHEMA_INVALID", err)
	}
}

// TestViewUsersDumpProjection:读回投影四态 + 非 NAS 形状 typed 422。
func TestViewUsersDumpProjection(t *testing.T) {
	art, err := RenderUsers(UsersInput{
		Dir: "/srv/media",
		Users: []UserSpec{
			{Username: "vtrw", SecretHash: "$5$salt$h1", Access: rights.AccessReadWrite},
			{Username: "vtro", SecretHash: "$5$salt$h2", Access: rights.AccessReadOnly},
			{Username: "vtdeny", SecretHash: "$5$salt$h3", Access: rights.AccessDeny},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	views, err := ViewUsersDump(art.Body)
	if err != nil {
		t.Fatalf("view dump: %v", err)
	}
	byName := map[string]UserView{}
	for _, v := range views {
		byName[v.Username] = v
	}
	if v := byName["vtrw"]; !v.Enabled || v.Access != rights.DisplayReadWrite || !v.Mappable {
		t.Fatalf("rw projection = %+v", v)
	}
	if v := byName["vtro"]; !v.Enabled || v.Access != rights.DisplayReadOnly || !v.Mappable {
		t.Fatalf("ro projection = %+v", v)
	}
	if v := byName["vtdeny"]; v.Enabled || v.Access != rights.DisplayDeny || !v.Mappable {
		t.Fatalf("deny projection = %+v (DENY 是 status=0 记录,源字节区分)", v)
	}

	// 宿主调优的超集权限集 = 不可映射(mappable=false,display 空)。
	tuned := strings.Replace(art.Body, "\n          \"download\"\n", "\n          \"download\",\n          \"upload\"\n", 1)
	views, err = ViewUsersDump(tuned)
	if err != nil {
		t.Fatalf("tuned view: %v", err)
	}
	for _, v := range views {
		if v.Username == "vtro" && (v.Mappable || v.Access != "") {
			t.Fatalf("tuned ro projection = %+v, want unmappable with empty display", v)
		}
	}

	// 非 NAS 形状(锚缺席)= typed 422,不猜。
	if _, err := ViewUsersDump(`{"users":[]}`); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("foreign dump err = %v, want SCHEMA_INVALID", err)
	}
}

// TestExportedValidators:导出判定面与渲染入口同一词表(装配的供给缝在
// 触库前拒绝越形输入)。
func TestExportedValidators(t *testing.T) {
	if err := ValidateUsername("alu.ok-1"); err != nil {
		t.Fatalf("valid username rejected: %v", err)
	}
	for _, bad := range []string{"", "-flag", ".dot", "has space", "co:lon", "quo\"te", strings.Repeat("a", 65)} {
		if err := ValidateUsername(bad); err == nil {
			t.Fatalf("username %q must be refused", bad)
		}
	}
	if err := ValidatePublicKeyLine("ssh-ed25519 AAAAC3NzaC1lZDI1NTE5 test@host"); err != nil {
		t.Fatalf("valid key line rejected: %v", err)
	}
	if err := ValidatePublicKeyLine("two\nlines"); err == nil {
		t.Fatal("multi-line key must be refused")
	}
	if err := ValidatePublicKeyLine(""); err == nil {
		t.Fatal("empty key line must be refused")
	}
}

// TestDigestMatchesArtifact:Digest 与渲染产物摘要按构造可比(装配基线
// 缝的判据)。
func TestDigestMatchesArtifact(t *testing.T) {
	art, err := RenderUsers(UsersInput{
		Dir:   "/srv/media",
		Users: []UserSpec{{Username: "alu", SecretHash: "$5$salt$hash", Access: rights.AccessReadWrite}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if Digest(art.Body) != art.Digest {
		t.Fatalf("Digest read-back %s != artifact digest %s", Digest(art.Body), art.Digest)
	}
	if Digest(art.Body+" ") == art.Digest {
		t.Fatal("a one-byte change must move the digest")
	}
}
