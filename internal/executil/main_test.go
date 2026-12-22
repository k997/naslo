package executil

// Test-side command classes: every acceptance scenario runs REAL child
// processes (真子进程实弹) — fake injection cannot exercise the exec
// classification this package owns (docs/lessons/concurrency.md §3:
// 测试必须含真实信号注入腿). All classes are registered in TestMain (the
// init-time posture); Seal fires on the first Run/Start, so production code
// must never register on the request path.

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// bins holds the resolved absolute paths of the test binaries (LookPath at
// TestMain — the class pins the resolved absolute path, never a lookup name).
var bins map[string]string

// shScriptArgv is the argv shape of the test sh-c class: exactly
// ["-c", <script>] (the harness face for parameterized scripts). Production
// classes must pin argv with ExactArgs-style shapes — a general sh-c face is
// a test fixture, NOT a provider posture (no shell, argv only).
func shScriptArgv(args []string) error {
	if len(args) != 2 || args[0] != "-c" || args[1] == "" {
		return fmt.Errorf("argv must be [-c <script>], got %q", args)
	}
	return nil
}

func TestMain(m *testing.M) {
	bins = map[string]string{}
	for _, name := range []string{"sh", "env", "sleep", "dd", "yes"} {
		path, err := exec.LookPath(name)
		if err != nil {
			fmt.Fprintf(os.Stderr, "executil tests: required binary %q not found: %v\n", name, err)
			os.Exit(1)
		}
		bins[name] = path
	}
	registerTestClasses()
	os.Exit(m.Run())
}

func registerTestClasses() {
	for _, c := range []Class{
		{Name: "test.env", Bin: bins["env"], Args: ExactArgs(),
			EnvKeys: []string{"NASLO_TEST_TOKEN"}, Timeout: 30 * time.Second, CancelSafe: true},
		{Name: "test.env-print-foo", Bin: bins["sh"], Args: ExactArgs("-c", `printf '%s' "[$FOO]"`),
			Timeout: 30 * time.Second, CancelSafe: true},
		{Name: "test.self-kill", Bin: bins["sh"], Args: ExactArgs("-c", "kill -9 $$"),
			Timeout: 30 * time.Second, CancelSafe: true},
		{Name: "test.self-kill-unsafe", Bin: bins["sh"], Args: ExactArgs("-c", "kill -9 $$"),
			Timeout: 30 * time.Second, CancelSafe: false},
		// A self-SIGKILL that writes BOTH pipes before dying: the stream face
		// must deliver stdout (live) and bounded stderr (captured) next to
		// the typed kill.
		{Name: "test.self-kill-unsafe-echo", Bin: bins["sh"], Args: ExactArgs("-c", "printf out; printf err 1>&2; kill -9 $$"),
			Timeout: 30 * time.Second, CancelSafe: true},
		{Name: "test.exit3", Bin: bins["sh"], Args: ExactArgs("-c", "exit 3"),
			Timeout: 30 * time.Second, CancelSafe: true},
		{Name: "test.slow-300ms", Bin: bins["sleep"], Args: ExactArgs("60"),
			Timeout: 300 * time.Millisecond, CancelSafe: true},
		{Name: "test.slow-60s", Bin: bins["sleep"], Args: ExactArgs("60"),
			Timeout: 60 * time.Second, CancelSafe: true},
		{Name: "test.slow-unsafe-300ms", Bin: bins["sleep"], Args: ExactArgs("60"),
			Timeout: 300 * time.Millisecond, CancelSafe: false},
		{Name: "test.sh-c", Bin: bins["sh"], Args: shScriptArgv,
			Timeout: 60 * time.Second, CancelSafe: true},
		{Name: "test.yes", Bin: bins["yes"], Args: ExactArgs(),
			Timeout: 60 * time.Second, CancelSafe: true},
		// 1.5 GiB of zero bytes streamed out of dd (≥ 1 GiB per the
		// acceptance criterion; bs=1MiB count=1536 = 1610612736 bytes).
		{Name: "test.stream-dd", Bin: bins["dd"], Args: ExactArgs("if=/dev/zero", "bs=1MiB", "count=1536"),
			Timeout: 5 * time.Minute, CancelSafe: true},
		// Bounded-capture pin: stdout limit 5, child emits 11 bytes.
		{Name: "test.hello-bounded", Bin: bins["sh"], Args: ExactArgs("-c", "printf hello-world"),
			Timeout: 30 * time.Second, CancelSafe: true, StdoutLimit: 5},
		// The orphaned-grandchild shape: sh exits at once, a background
		// sleep inherits the stdout pipe and keeps it open — WaitDelay must
		// bound the drain window.
		{Name: "test.grandchild-pipe", Bin: bins["sh"], Args: ExactArgs("-c", "sleep 30 & exit 0"),
			Timeout: 30 * time.Second, CancelSafe: true, WaitDelay: 500 * time.Millisecond},
		// Start-failure pin: a registered absolute path that cannot exist.
		{Name: "test.missing-bin", Bin: "/nonexistent/executil-test-missing-binary", Args: ExactArgs(),
			Timeout: 30 * time.Second, CancelSafe: true},
		// stdin 面(naslo-f7k.3)固定装置:cat 直通(逐字节交付断言)、
		// argv/env 回显器(秘密负断言)、无 stdin 类(形状拒绝)、提前关闭
		// stdin 的类(写失败分类裁决:观察到的退出 + StdinComplete=false)、
		// 哨兵类(超限拒绝的零副作用断言)。
		{Name: "test.stdin-cat", Bin: bins["sh"], Args: ExactArgs("-c", "cat"),
			Timeout: 30 * time.Second, CancelSafe: true, StdinMax: 512},
		{Name: "test.stdin-argv-env", Bin: bins["sh"],
			Args:    ExactArgs("-c", `printf 'ARGS:'; printf ' [%s]' "$@"; printf '\nENV:\n'; env | sort`),
			Timeout: 30 * time.Second, CancelSafe: true, StdinMax: 512},
		{Name: "test.stdin-nostdin", Bin: bins["sh"], Args: ExactArgs("-c", "exit 0"),
			Timeout: 30 * time.Second, CancelSafe: true, StdinMax: 0},
		{Name: "test.stdin-close-early", Bin: bins["sh"], Args: ExactArgs("-c", "exec 0<&-; sleep 1; exit 0"),
			Timeout: 30 * time.Second, CancelSafe: true, StdinMax: 512},
		{Name: "test.stdin-sentinel", Bin: bins["sh"], Args: sentinelScriptArgv,
			Timeout: 30 * time.Second, CancelSafe: true, StdinMax: 8},
	} {
		Register(c)
	}
}

// sentinelScriptArgv is the test.stdin-sentinel shape: ["-f", <path>] — the
// child touches <path> so a pre-spawn refusal is provable by the file's
// absence (zero side effects).
func sentinelScriptArgv(args []string) error {
	if len(args) != 2 || args[0] != "-f" || args[1] == "" {
		return fmt.Errorf("argv must be [-f SENTINEL], got %q", args)
	}
	return nil
}

// argv helpers: the exact vectors the test classes pin (tests must speak the
// class's argv shape — the whitelist refuses everything else).

func shScript(script string) []string { return []string{"-c", script} }

func slowArgs() []string { return []string{"60"} }

func ddArgs() []string { return []string{"if=/dev/zero", "bs=1MiB", "count=1536"} }

// parseEnv turns /usr/bin/env output into a map.
func parseEnv(out []byte) map[string]string {
	env := map[string]string{}
	for _, line := range strings.Split(string(out), "\n") {
		if k, v, ok := strings.Cut(line, "="); ok && k != "" {
			env[k] = v
		}
	}
	return env
}
