package gerbera

import (
	"context"
	"naslo/internal/errs"
	"naslo/internal/executil"
	"testing"
)

func TestLifecycleAdminExecutionPreconditions(t *testing.T) {
	ctx := context.Background()
	calls := 0
	denied := errs.E(errs.CodeDependencyBlocked, "engine unavailable")
	life := &lifecycle{engine: func(context.Context) error { return denied }, run: func(context.Context, string, []string) (executil.Result, error) {
		calls++
		return executil.Result{}, nil
	}}
	if _, err := life.Stop(ctx, "naslo-gerbera-pin-abcdefghijklmnopqrstuv"); err != denied {
		t.Fatalf("stop precondition: %v", err)
	}
	if _, err := life.Deploy(ctx, "naslo-gerbera-pin-abcdefghijklmnopqrstuv", ConfigInput{}, Paths{}, "", 49500); err != denied {
		t.Fatalf("deploy precondition: %v", err)
	}
	if calls != 0 {
		t.Fatalf("precondition rejection touched container: %d", calls)
	}
	life.engine = func(context.Context) error { return nil }
	life.run = func(_ context.Context, class string, _ []string) (executil.Result, error) {
		calls++
		if class == ClassState {
			return executil.Result{ExitCode: 1, Stderr: []byte("Error: No such object: container")}, nil
		}
		return executil.Result{}, nil
	}
	st, err := life.Stop(ctx, "naslo-gerbera-pin-abcdefghijklmnopqrstuv")
	if err != nil || st.Present || calls != 2 {
		t.Fatalf("admin stop without scope store: %+v %v calls=%d", st, err, calls)
	}
}

// TestDeploySettleStateNeverEmptyOnVocabulary 钉 State 词表不变量
// (deploy.go:deployed/unknown 二词):settle 首轮容器状态读失败(观察
// 通道失败等)的早退路径,修前回执携带零值 ""——wire 上的二分消费者
// (api/sharing_gerbera.go 的 deployed/unknown 词汇)对 "" 行为未定义。
func TestDeploySettleStateNeverEmptyOnVocabulary(t *testing.T) {
	ctx := context.Background()
	life := &lifecycle{run: func(_ context.Context, class string, _ []string) (executil.Result, error) {
		if class == ClassState {
			// 观察通道失败:非缺席词形的意外 stderr → State 读失败。
			return executil.Result{ExitCode: 1, Stderr: []byte("dial unix /var/run/docker.sock: connect: no such file")}, nil
		}
		return executil.Result{}, nil
	}}
	receipt, err := life.settle(ctx, "naslo-gerbera-pin-abcdefghijklmnopqrstuv", ConfigInput{}, 49500, Occupancy{}, "test")
	if err != nil {
		t.Fatalf("settle: %v", err)
	}
	if receipt.State != "unknown" {
		t.Fatalf("early-exit settle State = %q, want the in-vocabulary \"unknown\"", receipt.State)
	}
}
