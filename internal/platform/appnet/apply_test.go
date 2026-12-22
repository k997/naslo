package appnet

// apply_test.go — Ensure 编排腿的钉测(注入 RunFunc,不碰真实引擎):
// argv 逐词形状(podman unshare nsenter --net=… nft …)、env 白名单、
// 读→删→写→读回次序、stdin 批脚本、每一步失败/对账不符的 fail-closed
// 上抛,以及 nil Run / 非绝对路径 / 空 RuntimeDir 的 typed 拒绝。

import (
	"context"
	"errors"
	"net/netip"
	"strings"
	"testing"

	"naslo/internal/errs"
)

// scriptedRun 是脚本化执行缝:按调用序回放 stdout/err,并逐字记录 argv、
// env 与 stdin 供断言。
type scriptedRun struct {
	calls []struct {
		argv  []string
		env   []string
		stdin string
	}
	stdouts []string // 每次调用的 stdout("" = 无输出)
	errs    []error  // 每次调用的错误(nil = 成功);超长回放最后一个
}

func (s *scriptedRun) run(_ context.Context, argv, env []string, stdin []byte) (string, error) {
	i := len(s.calls)
	s.calls = append(s.calls, struct {
		argv  []string
		env   []string
		stdin string
	}{argv, env, string(stdin)})
	out := ""
	if i < len(s.stdouts) {
		out = s.stdouts[i]
	}
	var err error
	if len(s.errs) > 0 {
		if i < len(s.errs) {
			err = s.errs[i]
		} else {
			err = s.errs[len(s.errs)-1]
		}
	}
	return out, err
}

func noopRun(_ context.Context, _ []string, _ []string, _ []byte) (string, error) { return "", nil }

func testConfig(run RunFunc) Config {
	return Config{PodmanBin: "/usr/bin/podman", RuntimeDir: "/run/user/1000", NftBin: "/usr/sbin/nft", Run: run}
}

func testSubnets(t *testing.T) []netip.Prefix {
	t.Helper()
	return []netip.Prefix{mp(t, "10.89.0.0/24"), mp(t, "10.89.1.0/24")}
}

// TestEnsureHappyPath 钉全序与形状:读(表在场)→ 删 → 写(stdin=整批)
// → 读回对账;argv 前缀逐词、env 只含白名单键。
func TestEnsureHappyPath(t *testing.T) {
	seam := &scriptedRun{
		// list(表在场)→ delete → apply(stdout 无关)→ list(读回)。
		stdouts: []string{"table inet " + Table + " {\n...\n}\n", "", "", sampleReadback},
	}
	cfg := testConfig(seam.run)
	if err := Ensure(context.Background(), cfg, testSubnets(t)); err != nil {
		t.Fatalf("ensure: %v", err)
	}
	if len(seam.calls) != 4 {
		t.Fatalf("ensure made %d calls, want 4 (list, delete, apply, list)", len(seam.calls))
	}
	enter := []string{"/usr/bin/podman", "unshare", "nsenter", "--net=/run/user/1000/containers/networks/rootless-netns/rootless-netns"}
	wantArgv := [][]string{
		append(append([]string{}, enter...), "/usr/sbin/nft", "list", "table", "inet", Table),
		append(append([]string{}, enter...), "/usr/sbin/nft", "delete", "table", "inet", Table),
		append(append([]string{}, enter...), "/usr/sbin/nft", "-f", "-"),
		append(append([]string{}, enter...), "/usr/sbin/nft", "list", "table", "inet", Table),
	}
	for i, want := range wantArgv {
		if strings.Join(seam.calls[i].argv, " ") != strings.Join(want, " ") {
			t.Fatalf("call %d argv = %q, want %q", i, seam.calls[i].argv, want)
		}
		if len(seam.calls[i].env) != 1 || seam.calls[i].env[0] != "XDG_RUNTIME_DIR=/run/user/1000" {
			t.Fatalf("call %d env = %v, want the single allowlisted key", i, seam.calls[i].env)
		}
	}
	rules, err := Plan(testSubnets(t))
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	if seam.calls[2].stdin != Ruleset(rules) {
		t.Fatalf("apply stdin is not the rendered ruleset:\n%q", seam.calls[2].stdin)
	}
	if seam.calls[0].stdin != "" || seam.calls[3].stdin != "" {
		t.Fatalf("read legs must not push stdin (got %q / %q)", seam.calls[0].stdin, seam.calls[3].stdin)
	}
}

// TestEnsureAbsentTableSkipsDelete 钉幂等首装臂:表不在场(读回空)时不
// 发 delete,直接写 + 读回。
func TestEnsureAbsentTableSkipsDelete(t *testing.T) {
	seam := &scriptedRun{stdouts: []string{"", "", sampleReadback}} // list(空)→ apply → list
	if err := Ensure(context.Background(), testConfig(seam.run), testSubnets(t)); err != nil {
		t.Fatalf("ensure: %v", err)
	}
	if len(seam.calls) != 3 {
		t.Fatalf("ensure made %d calls, want 3 (list, apply, list) when the table is absent", len(seam.calls))
	}
	for _, c := range seam.calls {
		if strings.Contains(strings.Join(c.argv, " "), " delete ") {
			t.Fatalf("delete must be skipped when the read shows the table absent: %v", c.argv)
		}
	}
}

// TestEnsureFailClosed 钉拒启面:执行失败(读/删/写/读回任一步)或读回
// 对账不符,Ensure 必须 typed 上抛——「不能确认隔离」绝不折算成功。
func TestEnsureFailClosed(t *testing.T) {
	boom := errors.New("spawn failed")
	cases := map[string]struct {
		stdouts []string
		errs    []error
	}{
		"list leg fails":     {stdouts: []string{""}, errs: []error{boom}},
		"delete leg fails":   {stdouts: []string{"table inet naslo_app_iso {\n}\n"}, errs: []error{nil, boom}},
		"apply leg fails":    {stdouts: []string{"", ""}, errs: []error{nil, nil, boom}},
		"readback leg fails": {stdouts: []string{"", "", ""}, errs: []error{nil, nil, nil, boom}},
		"readback drifts":    {stdouts: []string{"", ""}}, // 第三次读回空 → 对账不符
	}
	for name, c := range cases {
		seam := &scriptedRun{stdouts: c.stdouts, errs: c.errs}
		if err := Ensure(context.Background(), testConfig(seam.run), testSubnets(t)); err == nil {
			t.Fatalf("%s: ensure must fail closed", name)
		} else if !errs.Is(err, errs.CodeDependencyBlocked) {
			t.Fatalf("%s: want typed DEPENDENCY_BLOCKED, got %v", name, err)
		}
	}
}

// TestEnsureConfigRejections 钉接线形状(nil 缝 = typed 拒绝,库不内置
// exec;相对引擎路径与空 RuntimeDir 先于任何 spawn 拒绝)。
func TestEnsureConfigRejections(t *testing.T) {
	if err := Ensure(context.Background(), Config{PodmanBin: "/usr/bin/podman", RuntimeDir: "/run/user/1000"}, testSubnets(t)); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("nil Run accepted: %v", err)
	}
	cfg := testConfig((&scriptedRun{}).run)
	cfg.PodmanBin = "podman"
	if err := Ensure(context.Background(), cfg, testSubnets(t)); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("relative podman path accepted: %v", err)
	}
	cfg = testConfig((&scriptedRun{}).run)
	cfg.RuntimeDir = ""
	if err := Ensure(context.Background(), cfg, testSubnets(t)); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("empty runtime dir accepted: %v", err)
	}
}

// TestRootlessNetnsPath 钉确定性路径推导与空输入拒绝。
func TestRootlessNetnsPath(t *testing.T) {
	got, err := RootlessNetnsPath("/run/user/1000")
	if err != nil {
		t.Fatalf("netns path: %v", err)
	}
	if want := "/run/user/1000/containers/networks/rootless-netns/rootless-netns"; got != want {
		t.Fatalf("netns path = %q, want %q", got, want)
	}
	if _, err := RootlessNetnsPath(""); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("empty runtime dir accepted: %v", err)
	}
}

// 钉 naslo-90zn:NftBin 非空时必须绝对路径(注释自认的约束在
// validateConfig 真实执法;修前只钉 PodmanBin,相对路径原样进 spawn argv)。
func TestValidateConfigRejectsRelativeNftBin(t *testing.T) {
	cfg := testConfig(noopRun)
	cfg.NftBin = "nft"
	if err := validateConfig(cfg); err == nil {
		t.Fatal("relative NftBin must be refused at wiring shape validation")
	}
	cfg.NftBin = "/usr/sbin/nft"
	if err := validateConfig(cfg); err != nil {
		t.Fatalf("absolute NftBin with an otherwise valid config = %v, want accepted", err)
	}
}
