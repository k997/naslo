//go:build vmvertical

// 场景驱动（naslo-12pu）：blockshare-vertical.sh 的 target 侧驱动面——经
// Provider（blockshare.Backend）与 helper 客户端按 stage 驱动 LIO configfs
// 动作族，initiator 侧（nas-b）由场景脚本经 ./vm exec 编排。构建与执行：
//
//	GOOS=linux GOARCH=amd64 go test -tags vmvertical -c \
//	  ./internal/providers/targetcli -o targetcli-scenario.test
//	scp 到节点后 root 运行：
//	sudo env BS_SOCKET=<socket> BS_STAGE=<stage> BS_TARGET=<iqn> \
//	  BS_INITIATOR=<initiator iqdn> BS_BACKING=/dev/... BS_KIND=block-device \
//	  BS_LUN=1 BS_UID=<backstore 身份种子> ./targetcli-scenario.test \
//	  -test.v -test.run TestVMScenario
//
// stage 词表：probe（在册性+端口+快照读回逐字）/ up（create→map→grant→
// observe 全链证实）/ observe（纯读回，重启恢复腿用）/ save（显式
// saveconfig 快照）/ down（revoke→unmap→destroy→缺席证实）/ absence
// （诚实缺席：Types 封闭词表逐字 + 未登记 auth 动作 typed ACTION_UNKNOWN
// 拒绝 + Probe Detail 逐字）。常态单测（无 tag）完全不编译本文件。
package targetcli

import (
	"context"
	"encoding/json"
	"os"
	"strconv"
	"testing"
	"time"

	"naslo/internal/domain/blockshare"
	"naslo/internal/errs"
	"naslo/internal/helper"
)

const (
	envSocket    = "BS_SOCKET"
	envStage     = "BS_STAGE"
	envTarget    = "BS_TARGET"
	envInitiator = "BS_INITIATOR"
	envBacking   = "BS_BACKING"
	envKind      = "BS_KIND"
	envLUN       = "BS_LUN"
	envUID       = "BS_UID"
)

func scenarioEnv(t *testing.T, key string) string {
	t.Helper()
	value := os.Getenv(key)
	if value == "" {
		t.Fatalf("%s is not set: scenario driver runs with an explicit environment only", key)
	}
	return value
}

func logJSON(t *testing.T, stage string, value any) {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("%s: marshal: %v", stage, err)
	}
	t.Logf("%s: %s", stage, raw)
}

func TestVMScenario(t *testing.T) {
	socket := os.Getenv(envSocket)
	if socket == "" {
		t.Skipf("%s is not set: scenario driver runs only", envSocket)
	}
	stage := scenarioEnv(t, envStage)
	client := helper.NewClient(socket)
	provider := New(client)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	// 每个阶段都先落 Types + Probe 逐字（封闭动作词表与在册性 Detail 是
	// 场景判词的固定证据面），再落端口与快照读回。
	types, err := client.Types(ctx)
	if err != nil {
		t.Fatalf("types: %v", err)
	}
	t.Logf("types: %v", types)

	probeRaw, err := client.Call(ctx, helper.ActionTargetcliProbe, helper.TargetcliEmptyPayload{})
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	t.Logf("probe raw: %s", probeRaw)

	observe := func(stage string) blockshare.TargetFacts {
		t.Helper()
		facts, err := provider.Observe(ctx, scenarioEnv(t, envTarget))
		if err != nil {
			t.Fatalf("%s observe: %v", stage, err)
		}
		logJSON(t, stage+" facts", facts)
		return facts
	}

	switch stage {
	case "probe":
		var probe helper.TargetcliProbeResult
		if err := json.Unmarshal(probeRaw, &probe); err != nil {
			t.Fatalf("probe decode: %v", err)
		}
		if !probe.Available {
			t.Fatalf("targetcli probe reports unavailable: %s", probe.Detail)
		}

	case "up":
		iqn := scenarioEnv(t, envTarget)
		initiator := scenarioEnv(t, envInitiator)
		backing := scenarioEnv(t, envBacking)
		kind := os.Getenv(envKind)
		if kind == "" {
			kind = string(blockshare.BackingBlockDevice)
		}
		lun := int64(1)
		if raw := os.Getenv(envLUN); raw != "" {
			parsed, parseErr := strconv.ParseInt(raw, 10, 64)
			if parseErr != nil {
				t.Fatalf("%s parse: %v", envLUN, parseErr)
			}
			lun = parsed
		}
		facts, err := provider.CreateTarget(ctx, iqn)
		if err != nil {
			t.Fatalf("create target: %v", err)
		}
		logJSON(t, "after create", facts)
		volume := blockshare.ResolvedVolume{UID: os.Getenv(envUID), Kind: blockshare.BackingKind(kind), Path: backing}
		if facts, err = provider.MapLUN(ctx, iqn, blockshare.LUNID(lun), volume); err != nil {
			t.Fatalf("map lun %d on %s: %v", lun, backing, err)
		}
		logJSON(t, "after map lun", facts)
		if facts, err = provider.GrantInitiator(ctx, iqn, initiator); err != nil {
			t.Fatalf("grant initiator: %v", err)
		}
		logJSON(t, "after grant", facts)
		facts = observe("up")
		if !facts.Present || !facts.HasLUN(blockshare.LUNID(lun)) || !facts.HasInitiator(initiator) {
			t.Fatalf("up chain did not read back: %+v", facts)
		}

	case "observe":
		observe("observe")

	case "save":
		raw, err := client.Call(ctx, helper.ActionTargetcliConfigSave, helper.TargetcliEmptyPayload{})
		if err != nil {
			t.Fatalf("config save: %v", err)
		}
		t.Logf("config save: %s", raw)

	case "down":
		iqn := scenarioEnv(t, envTarget)
		initiator := scenarioEnv(t, envInitiator)
		lun := int64(1)
		if raw := os.Getenv(envLUN); raw != "" {
			parsed, parseErr := strconv.ParseInt(raw, 10, 64)
			if parseErr != nil {
				t.Fatalf("%s parse: %v", envLUN, parseErr)
			}
			lun = parsed
		}
		facts, err := provider.RevokeInitiator(ctx, iqn, initiator)
		if err != nil {
			t.Fatalf("revoke initiator: %v", err)
		}
		logJSON(t, "after revoke", facts)
		if facts, err = provider.UnmapLUN(ctx, iqn, blockshare.LUNID(lun)); err != nil {
			t.Fatalf("unmap lun %d: %v", lun, err)
		}
		logJSON(t, "after unmap", facts)
		if facts, err = provider.DestroyTarget(ctx, iqn); err != nil {
			t.Fatalf("destroy target: %v", err)
		}
		logJSON(t, "after destroy", facts)
		facts = observe("down")
		if facts.Present || len(facts.LUNs) != 0 || len(facts.ACLs) != 0 {
			t.Fatalf("teardown did not read back absent: %+v", facts)
		}

	case "absence":
		// 诚实缺席腿：CHAP/discovery_auth 在动作词表外——对未登记 auth
		// 动作的调用必须得到 typed ACTION_UNKNOWN 拒绝（不是伪成功），
		// registered 列表逐字在案。Probe Detail（snapshot-only 措辞）逐字。
		_, err := client.Call(ctx, "targetcli.auth.grant", struct{}{})
		if err == nil {
			t.Fatal("unregistered auth action returned success: expected a typed refusal")
		}
		if !errs.Is(err, helper.CodeActionUnknown) {
			t.Fatalf("unregistered auth action refusal is not ACTION_UNKNOWN: %v", err)
		}
		t.Logf("absence refusal (typed ACTION_UNKNOWN): %v", err)

	default:
		t.Fatalf("unknown BS_STAGE %q (want probe|up|observe|save|down|absence)", stage)
	}

	portRaw, err := client.Call(ctx, helper.ActionTargetcliPortProbe, helper.TargetcliEmptyPayload{})
	if err != nil {
		t.Fatalf("port probe: %v", err)
	}
	t.Logf("port probe: %s", portRaw)

	inspectRaw, err := client.Call(ctx, helper.ActionTargetcliConfigInspect, helper.TargetcliEmptyPayload{})
	if err != nil {
		t.Fatalf("config inspect: %v", err)
	}
	t.Logf("config inspect: %s", inspectRaw)
}
