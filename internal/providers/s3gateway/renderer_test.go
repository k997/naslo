package s3gateway

// 渲染器钉测(naslo-lim.5):golden 字节、确定性、缺席参数不回填、
// 注入形状 typed 拒绝全谱。

import (
	"strings"
	"testing"

	"naslo/internal/errs"
)

// testInstanceUID 是测试输入的稳定实例 ID(pin- 前缀 + 22 字符 = 26,
// 登记面铸造形状;渲染输入必填,naslo-lim.2)。
const testInstanceUID = "pin-test000000000000000aaa"

func validRenderInput() RenderInput {
	return RenderInput{
		InstanceUID:   testInstanceUID,
		Endpoint:      Endpoint{Address: "127.0.0.1", Port: 7480},
		Region:        "us-east-1",
		RootPath:      "/srv/naslo/s3gw/inst/root",
		IamDir:        "/srv/naslo/s3gw/inst/iam",
		HealthPath:    "/health",
		Metadata:      MetadataXattr,
		ReadOnly:      false,
		BucketLinks:   true,
		AdminEndpoint: &Endpoint{Address: "127.0.0.1", Port: 7481},
		Buckets: []BucketSpec{
			{
				Name:    "media",
				DirName: "media",
				Grants: []Grant{
					{Account: "AKIA01ROETESTKEY", Actions: []string{"s3:ListBucket", "s3:GetObject"}},
				},
			},
			{Name: "docs", DirName: "docs"},
		},
	}
}

func TestRenderGolden(t *testing.T) {
	art, err := Render(validRenderInput())
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	want := `# Managed by naslo (s3gateway provider). Do not edit: NAS-owned serving plan. instance pin-test000000000000000aaa
gateway 127.0.0.1:7480
admin 127.0.0.1:7481
root /srv/naslo/s3gw/inst/root
iam /srv/naslo/s3gw/inst/iam
region us-east-1
health /health
tls off
metadata xattr
readonly false
bucketlinks true
bucket docs -> docs
bucket media -> media
grant media AKIA01ROETESTKEY s3:GetObject s3:ListBucket
`
	if art.Body != want {
		t.Fatalf("rendered body mismatch:\n--- got ---\n%s--- want ---\n%s", art.Body, want)
	}
	if len(art.Digest) != 64 {
		t.Fatalf("digest %q is not sha256 hex", art.Digest)
	}
	// 确定性:同输入恒同字节。
	again, err := Render(validRenderInput())
	if err != nil {
		t.Fatalf("re-render: %v", err)
	}
	if again.Body != art.Body || again.Digest != art.Digest {
		t.Fatal("render is not deterministic")
	}
}

func TestRenderAbsenceStaysAbsent(t *testing.T) {
	// naslo-5cq:缺席参数不回填。未声明的可选项(admin/health/versioning)
	// 整行缺席;显式声明才出现在 plan 字节里。
	in := validRenderInput()
	in.AdminEndpoint = nil
	in.HealthPath = ""
	in.VersioningDir = ""
	art, err := Render(in)
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	for _, banned := range []string{"admin ", "health ", "versioning-dir "} {
		if strings.Contains(art.Body, banned) {
			t.Fatalf("undeclared optional %q leaked into the plan body:\n%s", banned, art.Body)
		}
	}

	in.VersioningDir = "/srv/naslo/s3gw/versions"
	withV, err := Render(in)
	if err != nil {
		t.Fatalf("render with versioning: %v", err)
	}
	if !strings.Contains(withV.Body, "versioning-dir /srv/naslo/s3gw/versions\n") {
		t.Fatalf("declared versioning dir missing from plan:\n%s", withV.Body)
	}
}

func TestRenderMetadataVocabulary(t *testing.T) {
	base := validRenderInput()
	base.AdminEndpoint, base.HealthPath, base.Buckets = nil, "", nil

	nometa := base
	nometa.Metadata = MetadataNometa
	art, err := Render(nometa)
	if err != nil || !strings.Contains(art.Body, "metadata nometa\n") {
		t.Fatalf("nometa plan: %v / %s", err, artBody(art))
	}

	sidecar := base
	sidecar.Metadata = MetadataSidecar
	sidecar.SidecarDir = "/srv/naslo/s3gw/meta"
	sart, err := Render(sidecar)
	if err != nil || !strings.Contains(sart.Body, "metadata sidecar /srv/naslo/s3gw/meta\n") {
		t.Fatalf("sidecar plan: %v / %s", err, artBody(sart))
	}

	empty := base
	empty.Metadata = ""
	if _, err := Render(empty); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("absent metadata mode must be typed SCHEMA_INVALID, got %v", err)
	}

	mixed := base
	mixed.Metadata = MetadataXattr
	mixed.SidecarDir = "/srv/naslo/s3gw/meta"
	if _, err := Render(mixed); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("xattr + sidecar dir must be typed SCHEMA_INVALID, got %v", err)
	}
}

func artBody(a Artifact) string {
	if a.Body == "" {
		return "(empty artifact)"
	}
	return a.Body
}

func TestRenderTLSShapes(t *testing.T) {
	base := validRenderInput()
	base.AdminEndpoint, base.Buckets = nil, nil

	off := base
	off.TLS = TLS{}
	art, err := Render(off)
	if err != nil || !strings.Contains(art.Body, "tls off\n") {
		t.Fatalf("tls off plan: %v / %s", err, artBody(art))
	}

	on := base
	on.TLS = TLS{CertPath: "/srv/naslo/certs/cert.pem", KeyPath: "/srv/naslo/certs/key.pem"}
	tart, err := Render(on)
	if err != nil || !strings.Contains(tart.Body, "tls /srv/naslo/certs/cert.pem /srv/naslo/certs/key.pem\n") {
		t.Fatalf("tls plan: %v / %s", err, artBody(tart))
	}

	half := base
	half.TLS = TLS{CertPath: "/srv/naslo/certs/cert.pem"}
	if _, err := Render(half); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("half TLS pair must be typed SCHEMA_INVALID, got %v", err)
	}
}

func TestRenderTrustGate(t *testing.T) {
	in := validRenderInput()
	in.Endpoint = Endpoint{Address: "192.168.1.10", Port: 7480, Trusted: false}
	if _, err := Render(in); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("non-loopback without trust declaration must be typed SCHEMA_INVALID, got %v", err)
	}
	in.Endpoint.Trusted = true
	if _, err := Render(in); err != nil {
		t.Fatalf("non-loopback with trust declaration: %v", err)
	}
	loop := validRenderInput()
	loop.Endpoint = Endpoint{Address: "127.0.0.1", Port: 7480}
	if _, err := Render(loop); err != nil {
		t.Fatalf("loopback needs no declaration: %v", err)
	}
}

func TestRenderBucketNamingPinned(t *testing.T) {
	in := validRenderInput()
	cases := []struct {
		name   string
		refuse bool
	}{
		{"photos", false},
		{"my-bucket.name", false},
		{"abc", false},
		{"1234", false},
		{"ab", true},              // too short
		{"UPPER", true},           // 实机钉死:InvalidBucketName
		{"-lead", true},           // leading hyphen
		{"trail-", true},          // trailing hyphen
		{"double..dot", true},     // consecutive dots
		{"a-.b", true},            // -.
		{"a.-b", true},            // .-
		{"192.168.1.1", true},     // IP-shaped
		{"with_underscore", true}, // underscore
		{"with space", true},      // whitespace
		{"", true},                // empty
		{"with/slash", true},      // separator
	}
	for _, tc := range cases {
		in.Buckets = []BucketSpec{{Name: tc.name, DirName: tc.name}}
		_, err := Render(in)
		if tc.refuse && !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Errorf("bucket name %q: want typed refusal, got %v", tc.name, err)
		}
		if !tc.refuse && err != nil {
			t.Errorf("bucket name %q: want acceptance, got %v", tc.name, err)
		}
	}
}

func TestRenderInjectionRefusals(t *testing.T) {
	base := validRenderInput()

	// 路径形状(逃逸/结构字符)。
	badPaths := []string{"", "relative/path", "/with/../escape", "/with\nnewline", "/with#hash", "/with%percent", "/", "/trailing "}
	for _, p := range badPaths {
		in := base
		in.RootPath = p
		if _, err := Render(in); !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Errorf("root path %q: want typed refusal, got %v", p, err)
		}
	}

	// dir 名形状。
	badDirs := []string{"", ".", "..", "a/b", "a\\b", "-flag", "a b", "a\nb", "a%b"}
	for _, d := range badDirs {
		in := base
		in.Buckets = []BucketSpec{{Name: "photos", DirName: d}}
		if _, err := Render(in); !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Errorf("dir name %q: want typed refusal, got %v", d, err)
		}
	}

	// 账户形状。
	badAccounts := []string{"", "ab", "lower", "with space", "with-dash"}
	for _, a := range badAccounts {
		in := base
		in.Buckets = []BucketSpec{{Name: "photos", DirName: "photos",
			Grants: []Grant{{Account: a, Actions: []string{"s3:GetObject"}}}}}
		if _, err := Render(in); !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Errorf("account %q: want typed refusal, got %v", a, err)
		}
	}

	// 动作词汇(实机验证子集之外 typed 拒绝)。
	in := base
	in.Buckets = []BucketSpec{{Name: "photos", DirName: "photos",
		Grants: []Grant{{Account: "AKIA01TESTKEY", Actions: []string{"s3:NotARealAction"}}}}}
	if _, err := Render(in); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("out-of-vocabulary action must be typed SCHEMA_INVALID, got %v", err)
	}

	// 同账户两行 = 确定性矛盾。
	in = base
	in.Buckets = []BucketSpec{{Name: "photos", DirName: "photos", Grants: []Grant{
		{Account: "AKIA01TESTKEY", Actions: []string{"s3:GetObject"}},
		{Account: "AKIA01TESTKEY", Actions: []string{"s3:ListBucket"}},
	}}}
	if _, err := Render(in); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("duplicate account grant must be typed SCHEMA_INVALID, got %v", err)
	}

	// 重复 bucket 名。
	in = base
	in.Buckets = []BucketSpec{{Name: "photos", DirName: "photos"}, {Name: "photos", DirName: "e"}}
	if _, err := Render(in); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("duplicate bucket name must be typed SCHEMA_INVALID, got %v", err)
	}

	// 后端定律(实机钉死):bucket 名 = 根下条目名,无别名机制——
	// DirName ≠ Name 的映射是谎言,typed 拒绝。
	in = base
	in.Buckets = []BucketSpec{{Name: "media", DirName: "sf-media"}}
	if _, err := Render(in); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("bucket alias mapping must be typed SCHEMA_INVALID, got %v", err)
	}

	// versioning-dir 与 root 同路径(实机:网关拒绝启动)。
	in = base
	in.VersioningDir = in.RootPath
	if _, err := Render(in); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("versioning dir inside root must be typed SCHEMA_INVALID, got %v", err)
	}
}

func TestRenderSelfAudit(t *testing.T) {
	// 渲染器自检:任何一行都必须是渲染核的语法产物。这里是防御性回归
	// ——golden 已钉死字节,自检是未来发射 bug 的 fail-closed 底。
	art, err := Render(validRenderInput())
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	if err := assertRenderedShape(art.Body); err != nil {
		t.Fatalf("self-audit refused the renderer's own output: %v", err)
	}
	injected := strings.Replace(art.Body, "region us-east-1\n", "region us-east-1\nsudo rm -rf /\n", 1)
	if err := assertRenderedShape(injected); errs.Is(err, errs.CodeSchemaInvalid) == false {
		t.Fatalf("injected line must fail the self-audit, got %v", err)
	}
}
