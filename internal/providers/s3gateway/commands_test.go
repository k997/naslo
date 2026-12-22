package s3gateway

// 命令面钉测(naslo-lim.5):argv 构造器与白名单互钉(builder/policy 永不
// 漂移);version 输出解析逐字节钉死在真机样本;凭据永不上 argv。

import (
	"os"
	"strings"
	"testing"

	"naslo/internal/executil"
)

func TestGatewayArgsBuilderPolicyInterpin(t *testing.T) {
	in := validRenderInput()
	in.TLS = TLS{CertPath: "/srv/naslo/certs/cert.pem", KeyPath: "/srv/naslo/certs/key.pem"}
	in.ReadOnly = true
	in.VersioningDir = "/srv/naslo/s3gw/versions"
	args, err := GatewayArgs(in)
	if err != nil {
		t.Fatalf("build args: %v", err)
	}
	// 凭据永不上 argv(env 通道是唯一路径)。
	joined := strings.Join(args, " ")
	for _, banned := range []string{"secret", "SECRET", "ROOT_ACCESS", "ROOT_SECRET"} {
		if strings.Contains(joined, banned) {
			t.Fatalf("credential material leaked into argv: %s", joined)
		}
	}
	// 构造器的产出必须过白名单(互钉的第一半)。
	if err := gatewayArgsPolicy(args); err != nil {
		t.Fatalf("the builder's own output must pass the policy: %v\nargv: %q", err, args)
	}
	// 完整槽位形状(顺序钉死)。
	want := []string{
		"--port", "127.0.0.1:7480",
		"--admin-port", "127.0.0.1:7481",
		"--iam-dir", "/srv/naslo/s3gw/inst/iam",
		"--region", "us-east-1",
		"--health", "/health",
		"--cert", "/srv/naslo/certs/cert.pem",
		"--key", "/srv/naslo/certs/key.pem",
		"--readonly",
		"posix",
		"--bucketlinks",
		"--versioning-dir", "/srv/naslo/s3gw/versions",
		"/srv/naslo/s3gw/inst/root",
	}
	if len(args) != len(want) {
		t.Fatalf("argv shape drift:\n got %q\nwant %q", args, want)
	}
	for i := range want {
		if args[i] != want[i] {
			t.Fatalf("argv[%d] = %q, want %q\nfull: %q", i, args[i], want[i], args)
		}
	}
}

func TestGatewayArgsMinimalShape(t *testing.T) {
	// 缺席可选参数 = 对应旗标整段缺席(naslo-5cq:xattr 不造 --旗标)。
	in := validRenderInput()
	in.AdminEndpoint = nil
	in.HealthPath = ""
	in.VersioningDir = ""
	in.ReadOnly = false
	in.TLS = TLS{}
	in.Metadata = MetadataXattr
	args, err := GatewayArgs(in)
	if err != nil {
		t.Fatalf("build args: %v", err)
	}
	if err := gatewayArgsPolicy(args); err != nil {
		t.Fatalf("minimal shape must pass the policy: %v", err)
	}
	joined := strings.Join(args, " ")
	for _, banned := range []string{"--admin-port", "--health", "--cert", "--readonly", "--versioning-dir", "--sidecar", "--nometa"} {
		if strings.Contains(joined, banned) {
			t.Fatalf("absent optional %s leaked into argv: %s", banned, joined)
		}
	}
}

func TestGatewayArgsPolicyRefusesMutations(t *testing.T) {
	in := validRenderInput()
	good, err := GatewayArgs(in)
	if err != nil {
		t.Fatalf("build args: %v", err)
	}
	mutations := [][]string{
		append([]string{"--evil"}, good...),                                                                            // 前缀注入
		append(append([]string{}, good...), "extra"),                                                                   // 尾部多余
		{"--iam-dir", "/x", "--region", "r", "posix", "/x"},                                                            // 缺 --port
		{"--port", "127.0.0.1:7480", "--iam-dir", "/x", "--region", "r", "--sidecar", "/y", "posix", "/x"},             // sidecar 无声明
		{"--port", "-flag:1", "--iam-dir", "/x", "--region", "r", "posix", "/x"},                                       // 旗标形值
		{"--port", "127.0.0.1:7480", "--iam-dir", "relative", "--region", "r", "posix", "/x"},                          // 相对路径
		{"--port", "127.0.0.1:7480", "--iam-dir", "/x", "--region", "r", "--readonly", "posix", "/x", "--bucketlinks"}, // 尾部悬挂旗标
	}
	for i, m := range mutations {
		if err := gatewayArgsPolicy(m); err == nil {
			t.Fatalf("mutation %d passed the whitelist: %q", i, m)
		}
	}
}

func TestParseVersionLiveSample(t *testing.T) {
	raw, err := os.ReadFile("testdata/version.txt")
	if err != nil {
		t.Fatalf("read version sample: %v", err)
	}
	version, build, buildTime, err := parseVersion(string(raw))
	if err != nil {
		t.Fatalf("parse live sample: %v", err)
	}
	if version != "v1.8.0" ||
		build != "fd04bc1df2656298577b82667a4195c77f8c7563" ||
		buildTime != "2026-09-04T23:11:49Z" {
		t.Fatalf("live sample parse drifted: version=%q build=%q time=%q", version, build, buildTime)
	}
	// 形状外输出拒绝(不猜)。
	for _, junk := range []string{"", "not a version\n", "Version: v1.0\n"} {
		if _, _, _, err := parseVersion(junk); err == nil {
			t.Fatalf("junk %q must refuse to parse", junk)
		}
	}
}

func TestClassShapes(t *testing.T) {
	// GatewayArgs 产出的 argv 必须被 gateway 类的 policy 接受(不经全局
	// 注册表——Seal 后注册会 panic;policy 函数直验)。
	in := validRenderInput()
	args, err := GatewayArgs(in)
	if err != nil {
		t.Fatalf("build args: %v", err)
	}
	if err := gatewayArgsPolicy(args); err != nil {
		t.Fatalf("builder/policy drift: %v", err)
	}
	// version 类 argv 形状 = 精确 ["--version"]。
	if err := executil.ExactArgs("--version")([]string{"--version"}); err != nil {
		t.Fatalf("version argv shape: %v", err)
	}
	// admin 类 argv 形状 = 精确 ["admin", "list-users"](端点与凭据全走
	// env);子命令集封闭:create-user 不过(其 argv-secret 通道边界,
	// doc.go——只发现不创建,§6.1)。
	if err := executil.ExactArgs("admin", "list-users")([]string{"admin", "list-users"}); err != nil {
		t.Fatalf("admin argv shape: %v", err)
	}
	if err := executil.ExactArgs("admin", "list-users")([]string{"admin", "create-user"}); err == nil {
		t.Fatal("admin subcommand set is closed: create-user must not pass")
	}
}
