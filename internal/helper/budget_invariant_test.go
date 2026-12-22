package helper

// budget_invariant_test.go — naslo-aqs0:客户端缺省呼叫预算必须覆盖
// 全部动作族声明的子进程预算。修复前 defaultCallTimeout=5min 小于
// format(15min)/partition(10min)/wipe(10min) 族的声明,慢盘动作在默认
// 装配下必然在第 5 分钟折 OPERATION_UNCERTAIN,家族声明的预算不可达。
// 新增动作族时本测试强制保持对齐——超上界即红。

import (
	"testing"
	"time"
)

func TestClientDefaultBudgetCoversAllActionFamilies(t *testing.T) {
	families := []struct {
		name   string
		budget time.Duration
	}{
		{"format", formatFamilyTimeout},
		{"format.probe", formatProbeTimeout},
		{"wipe", wipeFamilyTimeout},
		{"wipe.probe", wipeProbeTimeout},
		{"mount", mountFamilyTimeout},
		{"network", networkFamilyTimeout},
		{"journal", journalFamilyTimeout},
		{"smart", smartFamilyTimeout},
		{"rollback", rollbackFamilyTimeout},
		{"smb-account", smbAccountTimeout},
		{"svc", svcFamilyTimeout},
		{"svc.read", svcReadTimeout},
		{"partition", partitionFamilyTimeout},
	}
	for _, f := range families {
		if f.budget > defaultCallTimeout {
			t.Errorf("%s family budget %s exceeds the client default call budget %s — a slow effect of this family can never settle through one call", f.name, f.budget, defaultCallTimeout)
		}
	}
	// 帧预算与呼叫预算解耦后的形状:帧级挂死防护保持原 5min 量级。
	if frameBudget >= defaultCallTimeout {
		t.Errorf("frame budget %s should stay below the call budget %s (per-frame IO vs whole-call patience)", frameBudget, defaultCallTimeout)
	}
	// 进程内效应预算(naslo-0jac8④)必须覆盖全部家族声明预算(它是 spawn 的
	// 父 ctx,短于类预算会把慢效应提前截断),同时留在客户端兜底呼叫预算
	// 之内(服务端先于客户端给出 typed 拒绝)。
	for _, f := range families {
		if f.budget > effectBudget {
			t.Errorf("%s family budget %s exceeds the in-process effect budget %s — the parent context would cut a slow effect short before its own class budget", f.name, f.budget, effectBudget)
		}
	}
	if effectBudget >= defaultCallTimeout {
		t.Errorf("effect budget %s should stay below the client call budget %s so the server answers with a typed refusal first", effectBudget, defaultCallTimeout)
	}
}
