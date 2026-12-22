//go:build vmvertical

// 场景驱动（naslo-12pu）：blockshare-vertical.sh 的 target 侧驱动面——经
// Provider（blockshare.Backend）与 helper 客户端按 stage 驱动 nvmet configfs
// 动作族，initiator 侧（nas-b）由场景脚本经 ./vm exec 编排。构建与执行：
//
//	GOOS=linux GOARCH=amd64 go test -tags vmvertical -c \
//	  ./internal/providers/nvmet -o nvmet-scenario.test
//	scp 到节点后 root 运行：
//	sudo env BS_SOCKET=<socket> BS_STAGE=<stage> BS_TARGET=<nqn> \
//	  BS_INITIATOR=<host nqn> BS_BACKING=/dev/... BS_KIND=block-device \
//	  BS_LUN=<nsid> ./nvmet-scenario.test -test.v -test.run TestVMScenario
//
// stage 词表：probe（在册性+端口+快照读回逐字）/ up（create 含 port 1 建
// 立与 subsystem 链接→map→grant→observe 全链证实）/ observe（纯读回）/
// down（revoke→unmap→destroy→缺席证实；port 目录按 hk3x 钉定形态留驻，
// 由场景 shell 收尾）/ absence（诚实缺席：Probe 的 Available=false 诚实
// Detail——重启后 configfs 缺席的现实——+ 快照在场 + Types 封闭词表 +
// 未登记 auth 动作 typed ACTION_UNKNOWN 拒绝）。常态单测（无 tag）完全不
// 编译本文件。
package nvmet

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
	// envProbeAbsent 置 1 时 absence 阶段断言 Probe 如实报告不可用
	//（重启后 configfs 缺席的诚实缺席腿）；置 0 只逐字落证据不断言。
	envProbeAbsent = "BS_PROBE_ABSENT"
	// envSnapshotExpected 置 1 时 absence 阶段断言快照文件在场（重启后
	// 「快照在但无自动恢复」的缺席腿一半）。
	envSnapshotExpected = "BS_SNAPSHOT_EXPECTED"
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

func scenarioLUN(t *testing.T) int64 {
	t.Helper()
	raw := os.Getenv(envLUN)
	if raw == "" {
		return 1
	}
	parsed, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		t.Fatalf("%s parse: %v", envLUN, err)
	}
	return parsed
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
	// 场景判词的固定证据面）。
	types, err := client.Types(ctx)
	if err != nil {
		t.Fatalf("types: %v", err)
	}
	t.Logf("types: %v", types)

	probeRaw, err := client.Call(ctx, helper.ActionNvmetProbe, helper.NvmetEmptyPayload{})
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
		var probe helper.NvmetProbeResult
		if err := json.Unmarshal(probeRaw, &probe); err != nil {
			t.Fatalf("probe decode: %v", err)
		}
		if !probe.Available {
			t.Fatalf("nvmet probe reports unavailable: %s", probe.Detail)
		}

	case "up":
		nqn := scenarioEnv(t, envTarget)
		host := scenarioEnv(t, envInitiator)
		backing := scenarioEnv(t, envBacking)
		kind := os.Getenv(envKind)
		if kind == "" {
			kind = string(blockshare.BackingBlockDevice)
		}
		lun := scenarioLUN(t)
		facts, err := provider.CreateTarget(ctx, nqn)
		if err != nil {
			t.Fatalf("create target: %v", err)
		}
		logJSON(t, "after create", facts)
		volume := blockshare.ResolvedVolume{Kind: blockshare.BackingKind(kind), Path: backing}
		if facts, err = provider.MapLUN(ctx, nqn, blockshare.LUNID(lun), volume); err != nil {
			t.Fatalf("map nsid %d on %s: %v", lun, backing, err)
		}
		logJSON(t, "after map namespace", facts)
		if facts, err = provider.GrantInitiator(ctx, nqn, host); err != nil {
			t.Fatalf("grant host: %v", err)
		}
		logJSON(t, "after grant", facts)
		facts = observe("up")
		if !facts.Present || !facts.HasLUN(blockshare.LUNID(lun)) || !facts.HasInitiator(host) {
			t.Fatalf("up chain did not read back: %+v", facts)
		}

	case "observe":
		observe("observe")

	case "down":
		nqn := scenarioEnv(t, envTarget)
		host := scenarioEnv(t, envInitiator)
		lun := scenarioLUN(t)
		facts, err := provider.RevokeInitiator(ctx, nqn, host)
		if err != nil {
			t.Fatalf("revoke host: %v", err)
		}
		logJSON(t, "after revoke", facts)
		if facts, err = provider.UnmapLUN(ctx, nqn, blockshare.LUNID(lun)); err != nil {
			t.Fatalf("unmap nsid %d: %v", lun, err)
		}
		logJSON(t, "after unmap", facts)
		if facts, err = provider.DestroyTarget(ctx, nqn); err != nil {
			t.Fatalf("destroy target: %v", err)
		}
		logJSON(t, "after destroy", facts)
		facts = observe("down")
		if facts.Present || len(facts.LUNs) != 0 || len(facts.ACLs) != 0 {
			t.Fatalf("teardown did not read back absent: %+v", facts)
		}

	case "absence":
		// 诚实缺席腿（重启后）：configfs nvmet 树缺席时 Probe 必须如实
		// Available=false（不是伪成功），Detail 逐字；快照文件在场但无
		// 人读它（BS_SNAPSHOT_EXPECTED=1 时断言）。未登记 auth 动作同样
		// 得到 typed ACTION_UNKNOWN 拒绝（in-band DH-HMAC-CHAP 同样在
		// 动作词表外）。
		var probe helper.NvmetProbeResult
		if err := json.Unmarshal(probeRaw, &probe); err != nil {
			t.Fatalf("probe decode: %v", err)
		}
		if os.Getenv(envProbeAbsent) == "1" {
			if probe.Available {
				t.Fatalf("absence leg expects an honest unavailable probe, got available: %+v", probe)
			}
			if probe.Detail == "" {
				t.Fatal("absence leg expects a non-empty honest Detail")
			}
			t.Logf("absence probe detail (逐字): %s", probe.Detail)
		}
		_, err := client.Call(ctx, "nvmet.auth.grant", struct{}{})
		if err == nil {
			t.Fatal("unregistered auth action returned success: expected a typed refusal")
		}
		if !errs.Is(err, helper.CodeActionUnknown) {
			t.Fatalf("unregistered auth action refusal is not ACTION_UNKNOWN: %v", err)
		}
		t.Logf("absence refusal (typed ACTION_UNKNOWN): %v", err)

	default:
		t.Fatalf("unknown BS_STAGE %q (want probe|up|observe|down|absence)", stage)
	}

	// absence 阶段（重启后）configfs nvmet 树缺席：端口探针走 configfs 根
	// 检查必然报错——缺席腿跳过它，只落快照读回（文件面，与 configfs 无关）。
	if stage != "absence" {
		portRaw, err := client.Call(ctx, helper.ActionNvmetPortProbe, helper.NvmetEmptyPayload{})
		if err != nil {
			t.Fatalf("port probe: %v", err)
		}
		t.Logf("port probe: %s", portRaw)
	}

	inspectRaw, err := client.Call(ctx, helper.ActionNvmetConfigInspect, helper.NvmetEmptyPayload{})
	if err != nil {
		t.Fatalf("config inspect: %v", err)
	}
	t.Logf("config inspect: %s", inspectRaw)
	if stage == "absence" && os.Getenv(envSnapshotExpected) == "1" {
		var status helper.NvmetConfigStatus
		if err := json.Unmarshal(inspectRaw, &status); err != nil {
			t.Fatalf("config inspect decode: %v", err)
		}
		if !status.Present || status.Bytes == 0 {
			t.Fatalf("absence leg expects the snapshot file to survive the restart: %+v", status)
		}
		t.Logf("snapshot survived the restart: bytes=%d sha256=%s", status.Bytes, status.SHA256)
	}
}
