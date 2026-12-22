package ftpsftp

// 渲染器钉测(naslo-lim.4):确定性、golden 逐字节(testdata 金样)与
// typed 拒绝矩阵(注入形状/准入违反/能力谎言,不转义绕过)。golden 更新
// 走 -update 金样旗(显式、留痕),测试永不静默重写金样。

import (
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"naslo/internal/domain/identity/rights"
	"naslo/internal/errs"
)

var updateGolden = flag.Bool("update", false, "rewrite the testdata golden files from the current renderer output")

// testInstanceUID 是测试输入的稳定实例 ID(pin- 前缀 + 22 字符 = 26,
// 登记面铸造形状;渲染输入必填,naslo-lim.2)。
const testInstanceUID = "pin-test000000000000000aaa"

// fixtureConfig 是金样配置输入(与 vertical_test 的实机腿同源形状)。
func fixtureConfig() ConfigInput {
	return ConfigInput{
		InstanceUID:      testInstanceUID,
		SFTP:             []SFTPBinding{{Address: "127.0.0.1", Port: 22022}},
		FTP:              []FTPBinding{{Address: "127.0.0.1", Port: 2121, TLSMode: TLSExplicit, CertificatePath: "/etc/naslo/sftpgo/ftps-cert.pem", CertificateKeyPath: "/etc/naslo/sftpgo/ftps-key.pem"}},
		HostKeys:         []string{"/var/lib/naslo/sftpgo/host_ed25519"},
		UsersDumpPath:    "/var/lib/naslo/sftpgo/users-dump.json",
		TemplatesPath:    "/usr/share/sftpgo/templates",
		PassivePortRange: PortRange{Start: 50000, End: 50100},
	}
}

// fixtureUsers 是金样用户输入:三种产品行各一。
func fixtureUsers() UsersInput {
	return UsersInput{
		Dir: "/srv/naslo/shares/media",
		Users: []UserSpec{
			{Username: "alice", SecretHash: "$5$naslonaslo$mxJi5yAkGbdjlTs1zU1p8jzP/ddRp366Crt8E03bf16", Access: rights.AccessReadWrite},
			{Username: "bob", PublicKeys: []string{"ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIExampleKeyMaterialForGolden naslo-bob"}, Access: rights.AccessReadOnly},
			{Username: "carol", SecretHash: "$5$nasloden$SomeHashMaterialForGoldenFixture", Access: rights.AccessDeny},
		},
	}
}

func TestRenderConfigGolden(t *testing.T) {
	art, err := RenderConfig(fixtureConfig())
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join("testdata", "config-golden.json")
	if *updateGolden {
		if err := os.WriteFile(path, []byte(art.Body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("golden missing (run with -update once): %v", err)
	}
	if art.Body != string(want) {
		t.Fatalf("rendered config bytes drift from the golden:\n--- rendered ---\n%s\n--- golden ---\n%s", art.Body, want)
	}
	// 确定性:同输入重渲染必须逐字节相同。
	again, err := RenderConfig(fixtureConfig())
	if err != nil || again.Digest != art.Digest {
		t.Fatalf("render is not deterministic: %s vs %s (%v)", again.Digest, art.Digest, err)
	}
}

func TestRenderUsersGolden(t *testing.T) {
	art, err := RenderUsers(fixtureUsers())
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join("testdata", "users-dump-golden.json")
	if *updateGolden {
		if err := os.WriteFile(path, []byte(art.Body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("golden missing (run with -update once): %v", err)
	}
	if art.Body != string(want) {
		t.Fatalf("rendered users bytes drift from the golden:\n--- rendered ---\n%s\n--- golden ---\n%s", art.Body, want)
	}
}

// TestRenderUsersFaceOrder 钉确定性来源:输入行乱序,渲染按用户名字节序。
func TestRenderUsersFaceOrder(t *testing.T) {
	in := UsersInput{Dir: "/srv/naslo/shares/media", Users: []UserSpec{
		{Username: "carol", SecretHash: "$5$a$b", Access: rights.AccessDeny},
		{Username: "alice", SecretHash: "$5$a$b", Access: rights.AccessReadWrite},
		{Username: "bob", SecretHash: "$5$a$b", Access: rights.AccessReadOnly},
	}}
	art, err := RenderUsers(in)
	if err != nil {
		t.Fatal(err)
	}
	orderly := []int{
		strings.Index(art.Body, "\"alice\""),
		strings.Index(art.Body, "\"bob\""),
		strings.Index(art.Body, "\"carol\""),
	}
	if orderly[0] < 0 || orderly[0] > orderly[1] || orderly[1] > orderly[2] {
		t.Fatalf("records are not in username order: %v\n%s", orderly, art.Body)
	}
}

// TestRenderUsersDigestInputOrderIndependent 钉 naslo-nvzj(修前红):同一
// 用户事实集、不同输入序 → 同一字节产物与同一 digest——id 必须按用户名
// 稳定序派生;输入序不是产品事实,不得参与基线身份。装配层以任意序
// (DB 无 ORDER BY、map 遍历)列举用户时,digest 随输入序漂移就是无变化
// Apply 上的假 RESOURCE_VERSION_CONFLICT。
func TestRenderUsersDigestInputOrderIndependent(t *testing.T) {
	rows := []UserSpec{
		{Username: "carol", SecretHash: "$5$a$b", Access: rights.AccessDeny},
		{Username: "alice", SecretHash: "$5$a$b", Access: rights.AccessReadWrite},
		{Username: "bob", SecretHash: "$5$a$b", Access: rights.AccessReadOnly},
	}
	forward, err := RenderUsers(UsersInput{Dir: "/srv/x", Users: rows})
	if err != nil {
		t.Fatal(err)
	}
	reversed, err := RenderUsers(UsersInput{Dir: "/srv/x", Users: []UserSpec{rows[2], rows[1], rows[0]}})
	if err != nil {
		t.Fatal(err)
	}
	if forward.Digest != reversed.Digest {
		t.Fatalf("same fact set, two input orders: digest %s vs %s — the id↔username mapping must derive from the username order, not the input order", forward.Digest, reversed.Digest)
	}
	if forward.Body != reversed.Body {
		t.Fatalf("same fact set renders different bytes:\n--- forward ---\n%s\n--- reversed ---\n%s", forward.Body, reversed.Body)
	}
	// id↔username 映射按用户名稳定序:alice=1/bob=2/carol=3,与输入序无关。
	var parsed renderedUsers
	if _, perr := parseManaged(forward.Body, usersKeys, func(raw map[string]json.RawMessage) error {
		return decodeUsers(raw, &parsed)
	}); perr != nil {
		t.Fatalf("parse back: %v", perr)
	}
	for i, want := range []string{"alice", "bob", "carol"} {
		if parsed.Users[i].Username != want || parsed.Users[i].ID != i+1 {
			t.Fatalf("record %d = %s/id%d, want %s/id%d (ids follow the username order)", i, parsed.Users[i].Username, parsed.Users[i].ID, want, i+1)
		}
	}
}

func TestRenderConfigTypedRefusals(t *testing.T) {
	base := fixtureConfig()
	cases := []struct {
		name   string
		mutate func(*ConfigInput)
	}{
		{"empty dump path", func(c *ConfigInput) { c.UsersDumpPath = "" }},
		{"relative dump path", func(c *ConfigInput) { c.UsersDumpPath = "rel/dump.json" }},
		{"relative templates path", func(c *ConfigInput) { c.TemplatesPath = "templates" }},
		{"bad port", func(c *ConfigInput) { c.SFTP[0].Port = 0 }},
		{"whitespace address", func(c *ConfigInput) { c.SFTP[0].Address = "127.0.0.1 " }},
		{"flag-shaped address", func(c *ConfigInput) { c.SFTP[0].Address = "-evil" }},
		{"duplicate sftp binding", func(c *ConfigInput) { c.SFTP = append(c.SFTP, c.SFTP[0]) }},
		{"duplicate ftp binding", func(c *ConfigInput) { c.FTP = append(c.FTP, c.FTP[0]) }},
		{"tls without certificate", func(c *ConfigInput) {
			c.FTP[0].CertificatePath = ""
			c.FTP[0].CertificateKeyPath = ""
		}},
		{"tls vocabulary", func(c *ConfigInput) { c.FTP[0].TLSMode = "starttls" }},
		{"bad passive range", func(c *ConfigInput) { c.PassivePortRange = PortRange{Start: 100, End: 50} }},
		{"bad host key path", func(c *ConfigInput) { c.HostKeys = []string{"relative/key"} }},
		{"duplicate host key", func(c *ConfigInput) { c.HostKeys = append(c.HostKeys, c.HostKeys[0]) }},
	}
	for _, tc := range cases {
		in := base
		tc.mutate(&in)
		_, err := RenderConfig(in)
		if !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Fatalf("%s: err = %v, want SCHEMA_INVALID", tc.name, err)
		}
	}
}

// TestRenderUsersEmptyGeneration(naslo-inkb 红测):零账号是合法空代际——
// 末位退出(最后一条 binding 停用/最后一个供给撤回)的渲染产物,不是拒
// 绝形状;旧代际(含已撤凭据)不得因「拒绝渲染空面」继续占据盘面。字节
// 确定性逐字钉死(naslo 锚 + 三个空数组)。
func TestRenderUsersEmptyGeneration(t *testing.T) {
	art, err := RenderUsers(UsersInput{})
	if err != nil {
		t.Fatalf("empty generation: %v", err)
	}
	want := "{\n  \"naslo\": {\n    \"managed\": true\n  },\n  \"users\": [],\n  \"folders\": [],\n  \"groups\": []\n}\n"
	if art.Body != want {
		t.Fatalf("empty generation body:\n%s\nwant:\n%s", art.Body, want)
	}
	again, err := RenderUsers(UsersInput{})
	if err != nil || again.Digest != art.Digest {
		t.Fatalf("empty render not deterministic: %s vs %s (%v)", again.Digest, art.Digest, err)
	}
}

func TestRenderUsersTypedRefusals(t *testing.T) {
	base := fixtureUsers()
	cases := []struct {
		name   string
		mutate func(*UsersInput)
	}{
		{"all deny", func(u *UsersInput) {
			u.Users = []UserSpec{{Username: "alice", SecretHash: "$5$a$b", Access: rights.AccessDeny}}
		}},
		{"duplicate row", func(u *UsersInput) {
			u.Users = append(u.Users, u.Users[0])
		}},
		{"contradictory rows", func(u *UsersInput) {
			u.Users = append(u.Users, UserSpec{Username: "alice", SecretHash: "$5$a$b", Access: rights.AccessReadOnly})
		}},
		{"vocabulary", func(u *UsersInput) {
			u.Users[0].Access = rights.ProductAccess("FULL")
		}},
		{"bad username", func(u *UsersInput) {
			u.Users[0].Username = "-evil"
		}},
		{"username with separator", func(u *UsersInput) {
			u.Users[0].Username = "ali:ce"
		}},
		{"plaintext secret", func(u *UsersInput) {
			u.Users[0].SecretHash = "hunter2"
		}},
		{"no credential", func(u *UsersInput) {
			u.Users[0].SecretHash = ""
		}},
		{"multiline public key", func(u *UsersInput) {
			u.Users[1].SecretHash = ""
			u.Users[1].PublicKeys = []string{"ssh-ed25519 AAAA line2\nrm -rf"}
		}},
		{"bad export path", func(u *UsersInput) { u.Dir = "/srv/../etc" }},
		{"root export", func(u *UsersInput) { u.Dir = "/" }},
	}
	for _, tc := range cases {
		in := base
		tc.mutate(&in)
		_, err := RenderUsers(in)
		if !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Fatalf("%s: err = %v, want SCHEMA_INVALID", tc.name, err)
		}
	}
}

// TestRenderUsersDenyRecord 钉 DENY 的源字节形状:status=0 + 最小合法权限
// (实测:空 permissions 记录整份 dump 被后端拒绝)。
func TestRenderUsersDenyRecord(t *testing.T) {
	art, err := RenderUsers(UsersInput{Dir: "/srv/x", Users: []UserSpec{
		{Username: "alice", SecretHash: "$5$a$b", Access: rights.AccessReadWrite},
		{Username: "carol", SecretHash: "$5$a$b", Access: rights.AccessDeny},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(art.Body, "\"username\": \"carol\"") {
		t.Fatalf("carol record missing:\n%s", art.Body)
	}
	seg := art.Body[strings.Index(art.Body, "\"carol\""):]
	if !strings.Contains(seg[:200], "\"status\": 0") {
		t.Fatalf("deny record must carry status 0:\n%s", seg[:200])
	}
}
