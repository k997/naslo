package appnet

// exec_test.go — 生产执行缝(executil 编译期类)的钉测:注册事实与类
// 形状(Bin/env 白名单/预算/取消安全)、argv 白名单的逐字验收与越形拒绝、
// 幂等/冲突重注册、RunFunc 的 argv0 漂移拒绝与结局翻译(typed 分类原样
// 上抛、非零退出 = DEPENDENCY_BLOCKED)、以及 Ensure×ExecRunFunc 的端到
// 端双钉(真实 spawn /bin/true,读回不符 fail-closed 收口)。超时/取消的
// kill 分类本体是 executil 的契约(其自有钉测),这里只钉取消路径穿过
// 本缝不折算。

import (
	"context"
	"errors"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/executil"
)

// 测试元组(每测试进程恰一次注册——executil 注册表是进程编译期表面):
// Bin 用 /bin/true(绝对路径、真实存在、立即退出 0)——spawn 的是 podman
// 位,nft 只是 argv 词,不需要存在为真二进制;runtimeDir 只进 argv 形状,
// 不需要存在。
const (
	testPodmanBin  = "/bin/true"
	testRuntimeDir = "/run/user/4242"
	testNftBin     = "/bin/true"
)

var registerOnce sync.Once

// registerTestClass 幂等注册测试类(全测试进程共享一份事实)。
func registerTestClass(t *testing.T) {
	t.Helper()
	registerOnce.Do(func() {
		ok, err := RegisterExecClass(testPodmanBin, testRuntimeDir, testNftBin)
		if err != nil || !ok {
			t.Fatalf("register test class: ok=%v err=%v", ok, err)
		}
	})
}

func testPrefix(t *testing.T) []netip.Prefix {
	t.Helper()
	return []netip.Prefix{mp(t, "10.89.0.0/24"), mp(t, "10.89.1.0/24")}
}

func TestRegisterExecClassShape(t *testing.T) {
	registerTestClass(t)
	c, ok := executil.Lookup(ClassNft)
	if !ok {
		t.Fatalf("class %q is not registered", ClassNft)
	}
	if c.Bin != testPodmanBin {
		t.Fatalf("class Bin = %q, want %q", c.Bin, testPodmanBin)
	}
	if len(c.EnvKeys) != 1 || c.EnvKeys[0] != "XDG_RUNTIME_DIR" {
		t.Fatalf("class env whitelist = %v, want exactly [XDG_RUNTIME_DIR]", c.EnvKeys)
	}
	if c.Timeout != nftLegTimeout {
		t.Fatalf("class timeout = %v, want %v", c.Timeout, nftLegTimeout)
	}
	if c.StdinMax != maxRulesetStdinBytes {
		t.Fatalf("class stdin budget = %d, want %d", c.StdinMax, maxRulesetStdinBytes)
	}
	if !c.CancelSafe {
		t.Fatal("isolation legs must be cancel-safe (nft batch apply is a single netlink transaction)")
	}
	// builder/policy 双钉:Ensure 实际产出的三种 argv 逐字过白名单。
	policy := c.Args
	for _, leg := range []string{"list", "delete", "apply"} {
		argv := ensureArgv(testPodmanBin, testRuntimeDir, testNftBin, leg)
		if err := policy(argv[1:]); err != nil {
			t.Fatalf("leg %s: Ensure argv fails its own class policy: %v (%v)", leg, err, argv)
		}
	}
}

func TestNftClassPolicyRejections(t *testing.T) {
	policy := nftClassPolicy("/run/user/1000/containers/networks/rootless-netns/rootless-netns", "/usr/sbin/nft")
	legal := []string{"unshare", "nsenter",
		"--net=/run/user/1000/containers/networks/rootless-netns/rootless-netns",
		"/usr/sbin/nft", "list", "table", "inet", Table}
	if err := policy(legal); err != nil {
		t.Fatalf("legal argv rejected: %v", err)
	}
	cases := map[string][]string{
		"empty":              {},
		"wrong verb":         append([]string{"exec", "nsenter"}, legal[2:]...),
		"wrong netns":        {"unshare", "nsenter", "--net=/run/user/999/containers/networks/rootless-netns/rootless-netns", "/usr/sbin/nft", "list", "table", "inet", Table},
		"wrong nft":          {"unshare", "nsenter", legal[2], "/usr/bin/nft", "list", "table", "inet", Table},
		"wrong table":        {"unshare", "nsenter", legal[2], "/usr/sbin/nft", "list", "table", "inet", "inet_peer"},
		"foreign subcommand": {"unshare", "nsenter", legal[2], "/usr/sbin/nft", "flush", "ruleset"},
		"trailing words":     append(append([]string{}, legal...), "-a"),
		"missing tail":       {"unshare", "nsenter", legal[2], "/usr/sbin/nft"},
		"relative binary":    {"unshare", "nsenter", legal[2], "nft", "list", "table", "inet", Table},
	}
	for name, argv := range cases {
		if err := policy(argv); err == nil {
			t.Fatalf("%s: argv outside the class shape must be rejected: %q", name, argv)
		}
	}
}

// TestNftClassPolicyRejectsResplitVectors 钉 naslo-r6lj:白名单是 argv
// 的逐元素相等,不是 join 后的整串相等——元素内含空格的重组向量与合法
// argv join 同串,也必须在逐元素面被拒(join 比较会让 podman 收到带空格
// 的非法命令名/参数;当前类 Bin 固定不可利用,形式缺陷先于向量演进封死)。
func TestNftClassPolicyRejectsResplitVectors(t *testing.T) {
	const netns = "/run/user/1000/containers/networks/rootless-netns/rootless-netns"
	policy := nftClassPolicy(netns, "/usr/sbin/nft")
	legal := []string{"unshare", "nsenter", "--net=" + netns, "/usr/sbin/nft",
		"list", "table", "inet", Table}
	vectors := map[string][]string{
		// 两元素并一(与 legal join 同串;自检钉住这一点,否则红得没道理)。
		"merged head words": {"unshare nsenter", "--net=" + netns, "/usr/sbin/nft",
			"list", "table", "inet", Table},
		// netns 与 nft 二进制并成一个元素。
		"merged netns and bin": {"unshare", "nsenter", "--net=" + netns + " /usr/sbin/nft",
			"list", "table", "inet", Table},
		// 词尾三词并一。
		"merged tail words": {"unshare", "nsenter", "--net=" + netns, "/usr/sbin/nft",
			"list table inet " + Table},
	}
	for name, argv := range vectors {
		if strings.Join(argv, " ") != strings.Join(legal, " ") {
			t.Fatalf("%s: self-check — vector must join identically to the legal argv, otherwise it is not a resplit vector (test bug)", name)
		}
		if err := policy(argv); err == nil {
			t.Fatalf("%s: an argv that merely joins to the legal string must be rejected (element-wise comparison): %q", name, argv)
		}
	}
}

func TestRegisterExecClassRejections(t *testing.T) {
	cases := map[string]struct {
		podman, runtimeDir, nft string
	}{
		"empty podman":     {"", "/run/user/1000", "/usr/sbin/nft"},
		"relative podman":  {"podman", "/run/user/1000", "/usr/sbin/nft"},
		"empty runtimeDir": {testPodmanBin, "", testNftBin},
		"relative nft":     {testPodmanBin, "/run/user/1000", "nft"},
	}
	for name, c := range cases {
		ok, err := RegisterExecClass(c.podman, c.runtimeDir, c.nft)
		if ok || !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Fatalf("%s: want typed SCHEMA_INVALID, got ok=%v err=%v", name, ok, err)
		}
	}
}

// TestRegisterExecClassAbsentNftHonest 钉诚实缺席:探测全缺席的主机上,
// 无显式路径的注册必须返回 (false, nil) 且不注册(探测分支先于事实账本
// 短路,与既有注册互不干扰);探测可得的主机该臂不可裁决,如实 skip。
func TestRegisterExecClassAbsentNftHonest(t *testing.T) {
	if ProbeNftBin() != "" {
		t.Skip("host has nft on the probe paths; the honest-absence arm is not adjudicable here")
	}
	ok, err := RegisterExecClass(testPodmanBin, "/run/user/4243", "")
	if ok || err != nil {
		t.Fatalf("probe-absent nft must skip registration honestly, got ok=%v err=%v", ok, err)
	}
}

// TestRegisterExecClassConflict 钉异事实重注册 = typed 冲突(一个进程一
// 份编译期注册表)。
func TestRegisterExecClassConflict(t *testing.T) {
	registerTestClass(t)
	ok, err := RegisterExecClass(testPodmanBin, "/run/user/9999", testNftBin)
	if ok || !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("conflicting re-registration: want typed refusal, got ok=%v err=%v", ok, err)
	}
	// 同事实重注册 = 幂等。
	if ok, err := RegisterExecClass(testPodmanBin, testRuntimeDir, testNftBin); !ok || err != nil {
		t.Fatalf("idempotent re-registration: ok=%v err=%v", ok, err)
	}
}

func TestExecRunFuncArgvDriftRefused(t *testing.T) {
	run := ExecRunFunc(testPodmanBin)
	argv := ensureArgv(testPodmanBin, testRuntimeDir, testNftBin, "list")
	argv[0] = "/bin/false"
	if _, err := run(context.Background(), argv, nil, nil); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("argv0 drift must be a typed INTERNAL refusal, got %v", err)
	}
	if _, err := run(context.Background(), nil, nil, nil); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("empty argv must be a typed INTERNAL refusal, got %v", err)
	}
}

// TestExecRunFuncCancelPath 钉取消分类穿越本缝不折算:已取消的 ctx 在
// spawn 前拒绝,答 typed EXEC_CANCELLED(Ensure 折算为 DEPENDENCY_BLOCKED,
// apply_test 已钉);本钉确认缝自身不改写分类。
func TestExecRunFuncCancelPath(t *testing.T) {
	registerTestClass(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	run := ExecRunFunc(testPodmanBin)
	argv := ensureArgv(testPodmanBin, testRuntimeDir, testNftBin, "list")
	_, err := run(ctx, argv, []string{"XDG_RUNTIME_DIR=" + testRuntimeDir}, nil)
	if !errs.Is(err, executil.CodeCancelled) {
		t.Fatalf("cancelled ctx: want typed EXEC_CANCELLED through the seam, got %v", err)
	}
}

func TestTranslateExecResult(t *testing.T) {
	// executil typed 错误原样上抛(分类不折算)。
	boom := errs.E(executil.CodeTimeout, "killed at the class deadline")
	if out, err := translateExecResult(executil.Result{}, boom); err == nil || !errs.Is(err, executil.CodeTimeout) || out != "" {
		t.Fatalf("typed kill must pass through: out=%q err=%v", out, err)
	}
	// 非零退出 = 已观察的确定失败 → DEPENDENCY_BLOCKED,取证面携带退出码。
	out, err := translateExecResult(executil.Result{ExitCode: 4, Stderr: []byte("syntax error\nline 2: something")}, nil)
	if !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("non-zero exit must be DEPENDENCY_BLOCKED, got %v", err)
	}
	if out != "" {
		t.Fatalf("failed leg must not deliver stdout, got %q", out)
	}
	var e *errs.Error
	if !errors.As(err, &e) || e.Details["exit"] != "4" {
		t.Fatalf("evidence face must carry the exit code: %v (%v)", err, e.Details)
	}
	// 成功 = stdout 原文交付。
	if out, err := translateExecResult(executil.Result{Stdout: []byte("table inet naslo_app_iso {\n}\n")}, nil); err != nil || out != "table inet naslo_app_iso {\n}\n" {
		t.Fatalf("clean exit: out=%q err=%v", out, err)
	}
}

func TestTranslateExecResultEvidenceCapped(t *testing.T) {
	big := strings.Repeat("x", 4096)
	_, err := translateExecResult(executil.Result{ExitCode: 1, Stderr: []byte(big)}, nil)
	var e *errs.Error
	if !errors.As(err, &e) || len(e.Details["stderr"]) > 512+3 {
		t.Fatalf("evidence face must stay bounded, got %d bytes", len(e.Details["stderr"]))
	}
}

// TestEnsureWithExecRunFunc 是缝×库的端到端双钉:Ensure 经真实 spawn
// (/bin/true) 走完 list→apply→readback,读回为空 → typed
// DEPENDENCY_BLOCKED——「不能确认隔离」穿过生产执行缝仍然 fail-closed,
// argv 形状全程被类白名单验收(任何漂移在 spawn 前拒绝)。
func TestEnsureWithExecRunFunc(t *testing.T) {
	registerTestClass(t)
	cfg := Config{
		PodmanBin:  testPodmanBin,
		RuntimeDir: testRuntimeDir,
		NftBin:     testNftBin,
		Run:        ExecRunFunc(testPodmanBin),
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	err := Ensure(ctx, cfg, testPrefix(t))
	if !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("fake engine readback must fail the ensure closed, got %v", err)
	}
}

// 编译期钉:ExecRunFunc 的返回值满足 RunFunc 契约(签名漂移即编译失败)。
var _ RunFunc = ExecRunFunc("")
