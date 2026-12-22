package container

// Test harness (restic 同规): the receipt-classification family pins REAL
// child processes wherever the classification is what is under test
// (docs/lessons/concurrency.md §3: fake injection cannot expose
// classification errors). The real-docker legs are gated on
// exec.LookPath("docker") + a daemon reachability probe; pure legs
// (naming, argv policies, receipt classification folding) always run.

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"naslo/internal/executil"
	"naslo/internal/testutil"
)

// dockerBin is the resolved absolute docker binary ("" when absent — every
// real-docker leg skips then; pure legs are unaffected).
var dockerBin string

// needDocker skips the real-docker legs when the binary is not provisioned.
func needDocker(t *testing.T) {
	t.Helper()
	if dockerBin == "" {
		t.Skip("docker binary not available")
	}
}

// needDaemon skips legs that additionally need a reachable docker daemon
// (the version class runs the real `docker version` probe).
func needDaemon(t *testing.T) {
	t.Helper()
	needDocker(t)
	res, err := executil.Run(t.Context(), ClassVersion, VersionArgs(), nil)
	if err != nil || res.ExitCode != 0 {
		t.Skipf("docker daemon not reachable (version probe: %v exit=%d)", err, res.ExitCode)
	}
	// 启动时孤儿清点(naslo-d64h):被杀会话遗留的 nas-* compose 栈在起
	// 本轮真栈之前回收(会话标记属主已死才回收;活栈/无标记只报告)。
	testutil.ReapOrphanStacks(t, dockerBin)
}

// needImage skips legs whose compose references an image that is not
// cached locally and cannot be pulled (offline CI honesty: t.Skip 登记).
func needImage(t *testing.T, image string) {
	t.Helper()
	needDaemon(t)
	res, err := executil.Run(t.Context(), "test.docker-images",
		[]string{"images", "-q", image}, nil)
	if err != nil || res.ExitCode != 0 || len(res.Stdout) == 0 {
		t.Skipf("image %q not available locally (network-free vertical slices skip)", image)
	}
}

func TestMain(m *testing.M) {
	if p, err := exec.LookPath("docker"); err == nil {
		dockerBin = p
		// Idempotent (Lookup-guarded): a no-op when the package init()
		// already registered.
		RegisterClasses(p)
		CheckClassShape(p)
	}
	registerTestClasses()
	os.Exit(m.Run())
}

func registerTestClasses() {
	sh, err := exec.LookPath("sh")
	if err != nil {
		// Pure legs (argv tables) do not need sh; the kill-classification
		// legs skip via needDocker. A missing sh is not fatal to the suite.
		return
	}
	// 真实自杀子进程腿:SIGKILL-self 的 sh,作为"被外部信号杀死"的
	// cancel-safe 类 (EXEC_KILLED) 与注入超时的同族真实腿。
	executil.Register(executil.Class{
		Name: "test.container-selfkill", Bin: sh,
		Args:    executil.ExactArgs("-c", "kill -9 $$"),
		Timeout: 30 * time.Second, CancelSafe: true,
	})
	// 真实超时腿:真 docker 二进制 + 1ns 类超时 —— 期限在 execve 完成
	// 前到达,classification 走真实的 EXEC_TIMEOUT 通道(restic
	// test.restic-version-tiny 同款决定性形状,无竞态)。Args 接受任意
	// argv:该腿承载的是生产命令类的原样 argv,被路由到 1ns 期限下。
	if dockerBin != "" {
		executil.Register(executil.Class{
			Name: "test.docker-timeout", Bin: dockerBin,
			Args:    func([]string) error { return nil },
			Timeout: time.Nanosecond, CancelSafe: true,
		})
		// 镜像存在性探测腿(竖切门控)。
		executil.Register(executil.Class{
			Name: "test.docker-images", Bin: dockerBin,
			Args:    imagesPolicy(),
			Timeout: 30 * time.Second, CancelSafe: true,
		})
	}
}

// imagesPolicy pins `images -q <image>` (test-harness leg only).
func imagesPolicy() executil.ArgvPolicy {
	return func(args []string) error {
		if len(args) != 3 || args[0] != "images" || args[1] != "-q" {
			return fmt.Errorf("argv must be exactly [images -q <image>], got %q", args)
		}
		if args[2] == "" || strings.HasPrefix(args[2], "-") {
			return fmt.Errorf("image %q is flag-shaped", args[2])
		}
		return nil
	}
}

// realRun is the production seam: executil.Run against the registered
// real docker classes.
func realRun(ctx context.Context, class string, args, env []string) (executil.Result, error) {
	return executil.Run(ctx, class, args, env)
}
