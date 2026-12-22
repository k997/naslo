//go:build vmvertical

// 真机竖切驱动（naslo-hk3x）：经 Provider（blockshare.Backend）与 helper
// 客户端在真实节点上驱动 nvmet configfs 动作族。构建与执行：
//
//	GOOS=linux GOARCH=amd64 go test -tags vmvertical -c \
//	  ./internal/providers/nvmet -o nvmet-vertical.test
//	scp 到节点后 sudo env NVMET_VERTICAL_SOCKET=/run/naslo/hk3x.sock \
//	  ./nvmet-vertical.test -test.v -test.run 'TestVMVertical...'
//
// 节点侧前置：helper 以 -nvmet-device-root /dev [-nvmet-device-root <file 根>]
// -nvmetcli-tool /usr/local/bin/nvmetcli 启动；nvmet/nvmet_tcp 已加载、configfs
// 已挂载。常态单测（无 tag）完全不编译本文件。词形证据的采集与销毁证明由
// 执行轮的 shell 观察腿负责，本文件只做 Provider 级断言与逐字日志。
package nvmet

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"testing"
	"time"

	"naslo/internal/domain/blockshare"
	"naslo/internal/errs"
	"naslo/internal/helper"
)

const (
	verticalSocket = "NVMET_VERTICAL_SOCKET"
	verticalFile   = "NVMET_VERTICAL_FILE" // file 型 backing 的绝对路径（缺省跳过该腿）

	verticalNQNMain  = "nqn.2026-01.org.naslo:hk3x-main"
	verticalNQNHost  = "nqn.2026-01.org.naslo:hk3x-host"
	verticalNQNHost2 = "nqn.2026-01.org.naslo:hk3x-host-2"

	verticalBlockBacking = "/dev/sda"
)

func verticalClient(t *testing.T) context.Context {
	t.Helper()
	socket := os.Getenv(verticalSocket)
	if socket == "" {
		t.Skipf("%s is not set: real-node vertical runs only", verticalSocket)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	t.Cleanup(cancel)
	return ctx
}

func logFacts(t *testing.T, stage string, facts blockshare.TargetFacts) {
	t.Helper()
	raw, err := json.Marshal(facts)
	if err != nil {
		t.Fatalf("marshal facts: %v", err)
	}
	t.Logf("%s facts: %s", stage, raw)
}

func logCall(t *testing.T, client *helper.Client, stage, action string, payload any) {
	t.Helper()
	raw, err := client.Call(context.Background(), action, payload)
	if err != nil {
		t.Logf("%s raw call %s REFUSED: %v", stage, action, err)
		return
	}
	t.Logf("%s raw call %s result: %s", stage, action, raw)
}

func wantRefusal(t *testing.T, stage string, err error, is func(error) bool, name string) {
	t.Helper()
	if err == nil {
		t.Fatalf("%s: expected %s refusal, got success", stage, name)
	}
	if !is(err) {
		t.Fatalf("%s: expected %s, got %v", stage, name, err)
	}
	t.Logf("%s refusal as expected (%s): %v", stage, name, err)
}

func TestVMVerticalProbe(t *testing.T) {
	ctx := verticalClient(t)
	client := helper.NewClient(os.Getenv(verticalSocket))

	types, err := client.Types(ctx)
	if err != nil {
		t.Fatalf("types: %v", err)
	}
	t.Logf("registered actions: %v", types)

	probe, err := New(client).Probe(ctx)
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	t.Logf("probe facts: present=%v detail=%q", probe.Present, probe.Detail)
	if !probe.Present {
		t.Fatalf("probe reports nvmet unavailable: %s", probe.Detail)
	}

	logCall(t, client, "probe", helper.ActionNvmetPortProbe, helper.NvmetEmptyPayload{})
	logCall(t, client, "probe", helper.ActionNvmetConfigInspect, helper.NvmetEmptyPayload{})
}

// TestVMVerticalUp 建立全链：subsystem → 裸盘 namespace → host allow →
// observe。成功后 configfs 留驻全链对象，供 shell 采集形状；由
// TestVMVerticalDown 撤销。
func TestVMVerticalUp(t *testing.T) {
	ctx := verticalClient(t)
	client := helper.NewClient(os.Getenv(verticalSocket))
	provider := New(client)

	facts, err := provider.CreateTarget(ctx, verticalNQNMain)
	if err != nil {
		t.Fatalf("create target: %v", err)
	}
	logFacts(t, "after create", facts)

	block := blockshare.ResolvedVolume{Kind: blockshare.BackingBlockDevice, Path: verticalBlockBacking}
	if facts, err = provider.MapLUN(ctx, verticalNQNMain, 1, block); err != nil {
		t.Fatalf("map nsid 1 on %s: %v", verticalBlockBacking, err)
	}
	logFacts(t, "after map block nsid 1", facts)

	if path := os.Getenv(verticalFile); path != "" {
		file := blockshare.ResolvedVolume{Kind: blockshare.BackingFile, Path: path}
		if facts, err = provider.MapLUN(ctx, verticalNQNMain, 2, file); err != nil {
			t.Fatalf("map nsid 2 on %s: %v", path, err)
		}
		logFacts(t, "after map file nsid 2", facts)
	}

	if facts, err = provider.GrantInitiator(ctx, verticalNQNMain, verticalNQNHost); err != nil {
		t.Fatalf("grant host: %v", err)
	}
	logFacts(t, "after grant host 1", facts)

	if facts, err = provider.GrantInitiator(ctx, verticalNQNMain, verticalNQNHost2); err != nil {
		t.Fatalf("grant host 2: %v", err)
	}
	logFacts(t, "after grant host 2", facts)

	facts, err = provider.Observe(ctx, verticalNQNMain)
	if err != nil {
		t.Fatalf("observe: %v", err)
	}
	logFacts(t, "observe", facts)
	if len(facts.LUNs) < 1 || len(facts.ACLs) != 2 {
		t.Fatalf("observe did not prove the up chain: %v", facts)
	}

	logCall(t, client, "up", helper.ActionNvmetPortProbe, helper.NvmetEmptyPayload{})
	logCall(t, client, "up", helper.ActionNvmetConfigInspect, helper.NvmetEmptyPayload{})
}

// TestVMVerticalErrors 钉拒绝词形：重名/重号/占用/非空销毁/保留 nsid/
// 词表外 kind/越界 backing/缺席 unmap/缺席 revoke/跨族 host 词形。
// 前置：TestVMVerticalUp 已建立全链。
func TestVMVerticalErrors(t *testing.T) {
	ctx := verticalClient(t)
	client := helper.NewClient(os.Getenv(verticalSocket))
	provider := New(client)

	_, err := provider.CreateTarget(ctx, verticalNQNMain)
	wantRefusal(t, "errors", err, func(e error) bool { return errors.Is(e, blockshare.ErrConflictTargetExists) }, "ErrConflictTargetExists")

	block := blockshare.ResolvedVolume{Kind: blockshare.BackingBlockDevice, Path: verticalBlockBacking}
	_, err = provider.MapLUN(ctx, verticalNQNMain, 1, block)
	wantRefusal(t, "errors", err, func(e error) bool { return errs.Is(e, errs.CodeAlreadyExists) }, "duplicate nsid ALREADY_EXISTS")

	if path := os.Getenv(verticalFile); path != "" {
		file := blockshare.ResolvedVolume{Kind: blockshare.BackingFile, Path: path}
		_, err = provider.MapLUN(ctx, verticalNQNMain, 3, file)
		wantRefusal(t, "errors", err, func(e error) bool { return errors.Is(e, blockshare.ErrConflictBackingOccupied) }, "ErrConflictBackingOccupied")
	}

	_, err = provider.DestroyTarget(ctx, verticalNQNMain)
	if err == nil {
		t.Fatal("destroy with children must be refused")
	}
	t.Logf("destroy-with-children refusal: %v", err)

	_, err = provider.MapLUN(ctx, verticalNQNMain, 0, block)
	wantRefusal(t, "errors", err, func(e error) bool { return errs.Is(e, errs.CodeSchemaInvalid) }, "reserved nsid SCHEMA_INVALID")

	_, err = provider.MapLUN(ctx, verticalNQNMain, 4, blockshare.ResolvedVolume{Kind: blockshare.BackingKind("banana"), Path: verticalBlockBacking})
	if err == nil {
		t.Fatal("word-form-foreign kind must be refused")
	}
	t.Logf("foreign kind refusal: %v", err)

	_, err = provider.MapLUN(ctx, verticalNQNMain, 5, blockshare.ResolvedVolume{Kind: blockshare.BackingBlockDevice, Path: "/etc/passwd"})
	if err == nil {
		t.Fatal("backing outside device roots must be refused")
	}
	t.Logf("outside-roots backing refusal: %v", err)

	_, err = provider.UnmapLUN(ctx, verticalNQNMain, 9)
	if err == nil {
		t.Fatal("absent nsid unmap must be refused")
	}
	t.Logf("absent nsid refusal: %v", err)

	_, err = provider.RevokeInitiator(ctx, verticalNQNMain, "nqn.2026-01.org.naslo:hk3x-absent")
	if err == nil {
		t.Fatal("absent host revoke must be refused")
	}
	t.Logf("absent host refusal: %v", err)

	_, err = provider.GrantInitiator(ctx, verticalNQNMain, "iqn.2026-01.org.naslo:cross-family")
	if err == nil {
		t.Fatal("cross-family host word form must be refused")
	}
	t.Logf("cross-family host refusal: %v", err)

	_, err = provider.DestroyTarget(ctx, "nqn.2026-01.org.naslo:hk3x-absent")
	if err == nil {
		t.Fatal("destroy absent subsystem must be refused")
	}
	t.Logf("destroy-absent refusal: %v", err)
}

// TestVMVerticalDown 撤销全链并证明零残留（Provider 视角）：revoke →
// unmap → destroy → observe absent → 再 create/destroy 幂等腿。
func TestVMVerticalDown(t *testing.T) {
	ctx := verticalClient(t)
	client := helper.NewClient(os.Getenv(verticalSocket))
	provider := New(client)

	facts, err := provider.RevokeInitiator(ctx, verticalNQNMain, verticalNQNHost2)
	if err != nil {
		t.Fatalf("revoke host 2: %v", err)
	}
	logFacts(t, "after revoke host 2", facts)

	if path := os.Getenv(verticalFile); path != "" {
		if facts, err = provider.UnmapLUN(ctx, verticalNQNMain, 2); err != nil {
			t.Fatalf("unmap nsid 2: %v", err)
		}
		logFacts(t, "after unmap file nsid 2", facts)
	}

	if facts, err = provider.RevokeInitiator(ctx, verticalNQNMain, verticalNQNHost); err != nil {
		t.Fatalf("revoke host 1: %v", err)
	}
	logFacts(t, "after revoke host 1", facts)

	if facts, err = provider.UnmapLUN(ctx, verticalNQNMain, 1); err != nil {
		t.Fatalf("unmap nsid 1: %v", err)
	}
	logFacts(t, "after unmap block nsid 1", facts)

	if facts, err = provider.DestroyTarget(ctx, verticalNQNMain); err != nil {
		t.Fatalf("destroy target: %v", err)
	}
	logFacts(t, "after destroy", facts)

	if facts, err = provider.Observe(ctx, verticalNQNMain); err != nil {
		t.Fatalf("observe after destroy: %v", err)
	}
	if facts.Present || len(facts.LUNs) != 0 || len(facts.ACLs) != 0 {
		t.Fatalf("subsystem did not read back absent: %v", facts)
	}
	logFacts(t, "observe absent", facts)

	// 销毁后同名重建必须成功（configfs rmdir 后 mkdir 的真实可重复性），
	// 随后再销毁一次回到零残留。
	if facts, err = provider.CreateTarget(ctx, verticalNQNMain); err != nil {
		t.Fatalf("recreate after destroy: %v", err)
	}
	logFacts(t, "after recreate", facts)
	if facts, err = provider.DestroyTarget(ctx, verticalNQNMain); err != nil {
		t.Fatalf("second destroy: %v", err)
	}
	logFacts(t, "after second destroy", facts)

	logCall(t, client, "down", helper.ActionNvmetPortProbe, helper.NvmetEmptyPayload{})
	logCall(t, client, "down", helper.ActionNvmetConfigInspect, helper.NvmetEmptyPayload{})
}
