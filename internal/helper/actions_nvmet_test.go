package helper

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"naslo/internal/errs"
)

func TestNvmetFamilyRequiresExplicitBackingAllowlist(t *testing.T) {
	registry := NewRegistry()
	_, err := registry.RegisterNvmetFamily(NvmetTools{NvmetcliTool: "/usr/sbin/nvmetcli"})
	if !errs.Is(err, CodeHelperConfigInvalid) {
		t.Fatalf("RegisterNvmetFamily without roots = %v, want HELPER_CONFIG_INVALID", err)
	}
}

func TestNvmetFamilyOmitsActionsWhenPinnedCLIIsAbsent(t *testing.T) {
	root := t.TempDir()
	registry := NewRegistry()
	registered, err := registry.RegisterNvmetFamily(NvmetTools{
		ConfigFSRoot:    filepath.Join(root, "configfs", "nvmet"),
		DeviceRoots:     []string{root},
		NvmetcliTool:    filepath.Join(root, "missing-nvmetcli"),
		PersistencePath: filepath.Join(root, "nvmet", "config.json"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(registered) != 0 || len(registry.Types()) != 0 {
		t.Fatalf("missing pinned nvmetcli registered actions %v / types %v", registered, registry.Types())
	}
}

func TestNvmetNQNIsPassedAsAnExactSafeConfigfsToken(t *testing.T) {
	const valid = "nqn.2014-08.org.naslo.host:disk-1"
	if err := validateNvmetNQN(valid); err != nil {
		t.Fatalf("valid NQN rejected: %v", err)
	}
	if err := validateNvmetNQN("nqn.2014-08.org.naslo/../../etc"); err == nil {
		t.Fatal("path traversal in NQN accepted")
	}
}

func TestNvmetConfigInspectTreatsSnapshotAsOpaqueBytes(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	if err := os.WriteFile(path, []byte("upstream snapshot bytes; format intentionally opaque\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	status, err := inspectNvmetConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if !status.Present || status.Bytes == 0 || status.SHA256 == "" {
		t.Fatalf("opaque snapshot status = %+v, want readable bytes and digest", status)
	}
}

func TestNvmetConfigInspectRejectsSymlinkAndWritableParent(t *testing.T) {
	dir := t.TempDir()
	actual := filepath.Join(dir, "actual")
	if err := os.Mkdir(actual, 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "linked")
	if err := os.Symlink(actual, link); err != nil {
		t.Fatal(err)
	}
	if _, err := inspectNvmetConfig(filepath.Join(link, "config.json")); !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("inspect through symlink parent = %v, want typed dependency refusal", err)
	}
	unsafe := filepath.Join(dir, "unsafe")
	if err := os.Mkdir(unsafe, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(unsafe, 0o770); err != nil {
		t.Fatal(err)
	}
	if _, err := inspectNvmetConfig(filepath.Join(unsafe, "config.json")); !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("inspect through group-writable parent = %v, want typed dependency refusal", err)
	}
}

func TestNvmetRootRejectsOrdinaryFilesystemDirectory(t *testing.T) {
	if err := checkNvmetRoot(t.TempDir()); !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("ordinary directory accepted as configfs root: %v", err)
	}
}

func TestNvmetProbeAndObserveFailClosedWithoutConfigFS(t *testing.T) {
	root := t.TempDir()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	registry := NewRegistry()
	if _, err := registry.RegisterNvmetFamily(NvmetTools{
		ConfigFSRoot:    filepath.Join(root, "missing-configfs", "nvmet"),
		DeviceRoots:     []string{root},
		NvmetcliTool:    exe,
		PersistencePath: filepath.Join(root, "nvmet", "config.json"),
	}); err != nil {
		t.Fatal(err)
	}

	probeEntry, ok := registry.lookup(ActionNvmetProbe)
	if !ok {
		t.Fatal("nvmet probe action was not registered with a pinned executable")
	}
	probe, err := probeEntry.prepare(json.RawMessage(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	result, err := probe.direct(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	probeFacts, ok := result.(NvmetProbeResult)
	if !ok || probeFacts.Available || probeFacts.Persistence != "snapshot-only" {
		t.Fatalf("nvmet probe result = %#v, want unavailable snapshot-only status", result)
	}

	observeEntry, ok := registry.lookup(ActionNvmetTargetObserve)
	if !ok {
		t.Fatal("nvmet observe action was not registered")
	}
	observe, err := observeEntry.prepare(json.RawMessage(`{"nqn":"nqn.2014-08.org.naslo.host:disk"}`))
	if err != nil {
		t.Fatal(err)
	}
	_, err = observe.direct(context.Background())
	if !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("observe without configfs = %v, want typed DEPENDENCY_BLOCKED", err)
	}
}

func TestNvmetMutationSequenceRequiresApplyPersistThenReadback(t *testing.T) {
	var order []string
	var lock sync.Mutex
	runner := RunnerFunc(func(_ context.Context, plan SpawnPlan) (Invocation, error) {
		order = append(order, "persist")
		if plan.Tool != "/usr/sbin/nvmetcli" || !reflect.DeepEqual(plan.Args, []string{"save", "/etc/nvmet/config.json"}) {
			t.Fatalf("persistence plan = %+v", plan)
		}
		if plan.CaptureStdout {
			t.Fatal("nvmet save stdout is not treated as evidence")
		}
		return Invocation{ExitCode: 0}, nil
	})
	effect := effect{sequence: &sequenceEffect{
		Lock: &lock,
		Apply: func(context.Context) (any, error) {
			order = append(order, "apply")
			return "changed", nil
		},
		Persist: &spawnEffect{Tool: "/usr/sbin/nvmetcli", Args: []string{"save", "/etc/nvmet/config.json"}, Timeout: time.Second},
		Verify: func(_ context.Context, applied any) (any, error) {
			order = append(order, "readback")
			if applied != "changed" {
				return nil, errors.New("missing apply result")
			}
			return "observed", nil
		},
	}}
	server := &Server{cfg: ServerConfig{Runner: runner}}
	result, err := server.execute(effect)
	if err != nil || result != "observed" {
		t.Fatalf("execute sequence = (%v, %v), want observed", result, err)
	}
	if !reflect.DeepEqual(order, []string{"apply", "persist", "readback"}) {
		t.Fatalf("sequence order = %v", order)
	}
}

func TestNvmetPersistenceFailureReturnsUncertainAndReleasesLock(t *testing.T) {
	var lock sync.Mutex
	runner := RunnerFunc(func(context.Context, SpawnPlan) (Invocation, error) {
		return Invocation{ExitCode: 1}, nil
	})
	server := &Server{cfg: ServerConfig{Runner: runner}}
	sequence := effect{sequence: &sequenceEffect{
		Lock:    &lock,
		Apply:   func(context.Context) (any, error) { return nil, nil },
		Persist: &spawnEffect{Tool: "/usr/sbin/nvmetcli", Args: []string{"save", "/etc/nvmet/config.json"}, Timeout: time.Second},
		Verify: func(context.Context, any) (any, error) {
			t.Fatal("read-back ran after persistence failure")
			return nil, nil
		},
	}}
	_, err := server.execute(sequence)
	if !errs.Is(err, CodeInvocationUncertain) {
		t.Fatalf("execute after failed save = %v, want INVOCATION_UNCERTAIN", err)
	}
	if !lock.TryLock() {
		t.Fatal("sequence lock remained held after persistence failure")
	}
	lock.Unlock()
}

// naslo-hk3x 实机钉测的红：revoke 只撤 allowed_hosts 链接时，configfs 的
// 全局 hosts/<nqn> 对象留驻且被 nvmetcli save 逐次序列化进快照。清理语义：
// 无任何子系统引用才删除，删除后必须读回缺席；仍被引用的对象保持原样。
func TestNvmetOrphanHostCleanupRemovesOnlyUnreferencedHostObjects(t *testing.T) {
	root := t.TempDir()
	host := "nqn.2014-08.org.naslo.host:orphan"
	if err := os.MkdirAll(filepath.Join(root, "hosts", host), 0o700); err != nil {
		t.Fatal(err)
	}
	// subsystem A 仍引用该 host：对象必须保持。
	linked := filepath.Join(root, "subsystems", "nqn.2014-08.org.naslo.sub:a", "allowed_hosts", host)
	if err := os.MkdirAll(filepath.Dir(linked), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "hosts", host), linked); err != nil {
		t.Fatal(err)
	}
	if err := removeOrphanNvmetHost(root, host); err != nil {
		t.Fatalf("referenced host object cleanup = %v, want kept", err)
	}
	if _, err := os.Lstat(filepath.Join(root, "hosts", host)); err != nil {
		t.Fatalf("referenced host object vanished: %v", err)
	}
	// 撤掉引用后同一对象成为孤儿：删除并读回缺席。
	if err := os.Remove(linked); err != nil {
		t.Fatal(err)
	}
	if err := removeOrphanNvmetHost(root, host); err != nil {
		t.Fatalf("orphan host object cleanup = %v, want removed", err)
	}
	if _, err := os.Lstat(filepath.Join(root, "hosts", host)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("orphan host object remained: %v", err)
	}
	// 对象本已缺席：幂等成功（重复 revoke 的收尾路径）。
	if err := removeOrphanNvmetHost(root, host); err != nil {
		t.Fatalf("absent host object cleanup = %v, want success", err)
	}
}

// naslo-8u98 红测：零长文件 backing 必须在零效应期的确定性门被拒。缺门时
// enable 被内核拒绝发生在 namespace 目录已建之后（configfs 已变更），折
// INVOCATION_UNCERTAIN；本可在 spawn 前拒绝。词形对照 targetcli 族
// gateTargetcliBacking 的既有 Size==0 拒绝门（actions_targetcli.go）。
func TestNvmetFileBackingRejectsZeroLengthFilesAtTheGate(t *testing.T) {
	root := t.TempDir()
	empty := filepath.Join(root, "empty.img")
	if err := os.WriteFile(empty, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	err := gateNvmetBacking([]string{root}, empty, "file")
	var typed *errs.Error
	if !errors.As(err, &typed) || !errs.Is(err, CodeHelperGateRefused) {
		t.Fatalf("zero-length file backing = %v, want HELPER_GATE_REFUSED", err)
	}
	if typed.Details["reason"] != ReasonNvmetObjectInvalid {
		t.Fatalf("zero-length refusal reason = %q, want %q", typed.Details["reason"], ReasonNvmetObjectInvalid)
	}

	// 钉在注册面上：拒绝发生在 prepare（Validate → Gates → Plan），即任何
	// configfs 写入与 nvmetcli spawn 之前。
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	registry := NewRegistry()
	if _, err := registry.RegisterNvmetFamily(NvmetTools{
		ConfigFSRoot:    filepath.Join(root, "configfs", "nvmet"),
		DeviceRoots:     []string{root},
		NvmetcliTool:    exe,
		PersistencePath: filepath.Join(root, "nvmet", "config.json"),
	}); err != nil {
		t.Fatal(err)
	}
	entry, ok := registry.lookup(ActionNvmetNamespaceMap)
	if !ok {
		t.Fatal("nvmet namespace map action was not registered")
	}
	payload, err := json.Marshal(NvmetNamespacePayload{
		NQN: "nqn.2014-08.org.naslo.host:disk-1", NSID: 1,
		Backing: empty, Kind: "file",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entry.prepare(payload); !errs.Is(err, CodeHelperGateRefused) {
		t.Fatalf("zero-length file backing at prepare = %v, want pre-spawn gate refusal", err)
	}
}

// naslo-4y00 钉测：nvmet 端口占用判定链——configfs 自有端口短路（内核自己
// 的 4420 监听是自有事实，不得被监听表绊倒）；外来套接字改读内核监听表
// （bind 试探有竞窗且探测自身短暂占端口，已拆除）；表不可读折 typed
// uncertain，绝不宣称空闲（fail-closed）。
func TestNvmetPortOccupiedDecidesFromConfigfsThenListenTables(t *testing.T) {
	seedForeignPort := func(t *testing.T, root string) {
		t.Helper()
		foreign := filepath.Join(root, "ports", "2")
		if err := os.MkdirAll(foreign, 0o700); err != nil {
			t.Fatal(err)
		}
		for path, value := range map[string]string{
			filepath.Join(foreign, "addr_trtype"):  "tcp",
			filepath.Join(foreign, "addr_trsvcid"): "1234",
		} {
			if err := os.WriteFile(path, []byte(value), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}

	t.Run("own_configfs_port_answers_shared_without_listen_tables", func(t *testing.T) {
		root := t.TempDir()
		seedForeignPort(t, root)
		own := filepath.Join(root, "ports", "1")
		if err := os.MkdirAll(own, 0o700); err != nil {
			t.Fatal(err)
		}
		for path, value := range map[string]string{
			filepath.Join(own, "addr_trtype"):  "tcp",
			filepath.Join(own, "addr_adrfam"):  "ipv4",
			filepath.Join(own, "addr_traddr"):  "0.0.0.0",
			filepath.Join(own, "addr_trsvcid"): "4420",
		} {
			if err := os.WriteFile(path, []byte(value), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		// 表上放一个通配监听：若判定误入监听表，自有端口会被绊成占用。
		stubProcNetTable(t, map[string][]byte{
			"/proc/net/tcp": procNetTableBytes(procNetListenRow("00000000", "1144")),
		})
		occupied, detail, err := nvmetPortOccupied(root, "1", "ipv4", "0.0.0.0")
		if err != nil || occupied {
			t.Fatalf("own port = (%v, %q, %v), want shared/free", occupied, detail, err)
		}
		if detail != "the configured nvmet port already uses this address" {
			t.Fatalf("own port detail = %q, want the shared word form", detail)
		}
	})

	t.Run("foreign_wildcard_listener_is_occupied", func(t *testing.T) {
		root := t.TempDir()
		seedForeignPort(t, root)
		stubProcNetTable(t, map[string][]byte{
			"/proc/net/tcp": procNetTableBytes(procNetListenRow("00000000", "1144")),
		})
		occupied, detail, err := nvmetPortOccupied(root, "1", "ipv4", "192.168.79.20")
		if err != nil || !occupied {
			t.Fatalf("foreign wildcard listener = (%v, %q, %v), want occupied", occupied, detail, err)
		}
		if !strings.Contains(detail, "is already occupied") {
			t.Fatalf("occupied detail = %q, want the occupied word form", detail)
		}
	})

	t.Run("unreadable_listen_tables_are_uncertain_never_free", func(t *testing.T) {
		root := t.TempDir()
		seedForeignPort(t, root)
		stubProcNetTableError(t, errors.New("procfs denied"))
		occupied, _, err := nvmetPortOccupied(root, "1", "ipv4", "192.168.79.20")
		if err == nil || occupied {
			t.Fatalf("unreadable tables = (%v, %v), want typed uncertain refusal", occupied, err)
		}
		if !errs.Is(err, CodeInvocationUncertain) {
			t.Fatalf("unreadable tables = %v, want INVOCATION_UNCERTAIN", err)
		}
	})
}

// naslo-gzml 钉测：销毁链收尾回收无引用端口——reclaim 语义（身份门 +
// 引用门）、双重读回（port 目录缺席 + 4420 不再监听）与漂移拒绝。监听
// 表缝与 port 目录存在性绑定，仿真内核"port 目录与监听同生死"的耦合。
func TestNvmetPortRetiredWhenLastSubsystemLeaves(t *testing.T) {
	seedPort := func(t *testing.T, root, traddr string, links ...string) string {
		t.Helper()
		portPath := filepath.Join(root, "ports", "1")
		if err := os.MkdirAll(filepath.Join(portPath, "subsystems"), 0o700); err != nil {
			t.Fatal(err)
		}
		for path, value := range map[string]string{
			filepath.Join(portPath, "addr_trtype"):  "tcp",
			filepath.Join(portPath, "addr_adrfam"):  "ipv4",
			filepath.Join(portPath, "addr_traddr"):  traddr,
			filepath.Join(portPath, "addr_trsvcid"): "4420",
		} {
			if err := os.WriteFile(path, []byte(value), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		for _, nqn := range links {
			if err := os.Symlink(filepath.Join(root, "subsystems", nqn), filepath.Join(portPath, "subsystems", nqn)); err != nil {
				t.Fatal(err)
			}
		}
		return portPath
	}
	listenTiedToPort := func(t *testing.T, portPath string) {
		t.Helper()
		saved := procNetTable
		procNetTable = func(name string) ([]byte, error) {
			if _, err := os.Lstat(portPath); err == nil {
				return procNetTableBytes(procNetListenRow("00000000", "1144")), nil
			}
			return procNetTableBytes(), nil
		}
		t.Cleanup(func() { procNetTable = saved })
		stubObserveWithHW(t, procNetTable)
	}
	// rmdirLikeConfigfs 让 tmpfs 假树按 configfs 语义 rmdir：default 属性
	// 文件与子目录随目录一并消失（内核 rmdir 行为的仿真，与 targetcli 族
	// 假树的既有约定一致）。
	rmdirLikeConfigfs := func(t *testing.T) {
		t.Helper()
		saved := removeNvmetPortDir
		removeNvmetPortDir = func(path string) error {
			entries, err := os.ReadDir(path)
			if err != nil {
				return err
			}
			for _, entry := range entries {
				if err := os.RemoveAll(filepath.Join(path, entry.Name())); err != nil {
					return err
				}
			}
			return os.Remove(path)
		}
		t.Cleanup(func() { removeNvmetPortDir = saved })
	}

	t.Run("unreferenced_matching_port_is_retired_and_listener_gone", func(t *testing.T) {
		root := t.TempDir()
		portPath := seedPort(t, root, "0.0.0.0")
		listenTiedToPort(t, portPath)
		rmdirLikeConfigfs(t)
		if err := retireNvmetPortIfUnreferenced(root, "1", "ipv4", "0.0.0.0"); err != nil {
			t.Fatalf("port reclaim = %v, want retired with the listener proven gone", err)
		}
		if _, err := os.Lstat(portPath); !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("reclaimed port remained: %v", err)
		}
	})

	t.Run("still_referenced_port_is_kept", func(t *testing.T) {
		root := t.TempDir()
		other := "nqn.2014-08.org.naslo.sub:other"
		if err := os.MkdirAll(filepath.Join(root, "subsystems", other), 0o700); err != nil {
			t.Fatal(err)
		}
		portPath := seedPort(t, root, "0.0.0.0", other)
		listenTiedToPort(t, portPath)
		if err := retireNvmetPortIfUnreferenced(root, "1", "ipv4", "0.0.0.0"); err != nil {
			t.Fatalf("referenced port reclaim = %v, want kept", err)
		}
		if _, err := os.Lstat(portPath); err != nil {
			t.Fatalf("referenced port was removed: %v", err)
		}
	})

	t.Run("foreign_identity_port_is_kept", func(t *testing.T) {
		root := t.TempDir()
		portPath := seedPort(t, root, "192.168.79.99")
		if err := retireNvmetPortIfUnreferenced(root, "1", "ipv4", "0.0.0.0"); err != nil {
			t.Fatalf("foreign port reclaim = %v, want kept without deletion", err)
		}
		if _, err := os.Lstat(portPath); err != nil {
			t.Fatalf("foreign port was removed: %v", err)
		}
	})

	t.Run("retired_port_still_listening_is_an_error", func(t *testing.T) {
		root := t.TempDir()
		seedPort(t, root, "0.0.0.0")
		rmdirLikeConfigfs(t)
		// 表恒有监听：目录摘除后监听仍在——内核漂移或外来套接字新占，
		// 二者不可区分，证据不可收割，必须如实上抛。
		saved := procNetTable
		procNetTable = func(string) ([]byte, error) {
			return procNetTableBytes(procNetListenRow("00000000", "1144")), nil
		}
		t.Cleanup(func() { procNetTable = saved })
		stubObserveWithHW(t, procNetTable)
		if err := retireNvmetPortIfUnreferenced(root, "1", "ipv4", "0.0.0.0"); err == nil {
			t.Fatal("port reclaimed while the service port still listens, want an error")
		}
	})

	t.Run("absent_port_is_idempotent_success", func(t *testing.T) {
		root := t.TempDir()
		if err := retireNvmetPortIfUnreferenced(root, "1", "ipv4", "0.0.0.0"); err != nil {
			t.Fatalf("absent port reclaim = %v, want success", err)
		}
	})
}

// naslo-y1ndq 红测：Apply 腿在 configfs 已变更后以 error 收尾（port 回收
// 失败/孤儿 host 清理失败/换靶）时，序列机械必须以「效应已落」处置——继续
// 跑 Persist 把已落内核态写进持久化快照，再把收尾错误折 UNCERTAIN。修复前
// execute 见 Apply 出错即 return，快照永不重写：已撤销 ACL/已销毁 target
// 在重启后由旧快照复活。Apply 以「非空摘要 + error」声明效应已落（空摘要
// + error 仍是零效应拒绝）。
func TestNvmetMutationPersistsLandedChangeWhenClosingLegFails(t *testing.T) {
	var runs []SpawnPlan
	runner := RunnerFunc(func(_ context.Context, plan SpawnPlan) (Invocation, error) {
		runs = append(runs, plan)
		return Invocation{ExitCode: 0}, nil
	})
	tail := nvmetUncertain("nvmet port reclaim after destroying the last subsystem is unproven: boom")
	seq, err := nvmetMutation("/usr/sbin/nvmetcli", "/etc/nvmet/config.json",
		func() (NvmetTargetFacts, sequenceOutcome, error) {
			return NvmetTargetFacts{}, sequenceOutcome{Digest: "digest-before", Landed: true}, tail
		},
		func() (NvmetTargetFacts, error) {
			t.Fatal("kernel read-back ran although the closing leg was already unproven")
			return NvmetTargetFacts{}, nil
		},
		func(NvmetTargetFacts) bool { return true })
	if err != nil {
		t.Fatalf("build sequence: %v", err)
	}
	server := &Server{cfg: ServerConfig{Runner: runner}}
	if _, err := server.execute(seq); !errs.Is(err, CodeInvocationUncertain) {
		t.Fatalf("landed change with a failed closing leg = %v, want INVOCATION_UNCERTAIN", err)
	}
	if len(runs) != 1 {
		t.Fatalf("persistence ran %d times after a landed change; the snapshot must still be rewritten (want exactly once)", len(runs))
	}
	if !reflect.DeepEqual(runs[0].Args, []string{"save", "/etc/nvmet/config.json"}) {
		t.Fatalf("persistence argv = %q, want the pinned save snapshot", runs[0].Args)
	}
}

// 零效应拒绝不得触发 Persist：Apply 以空摘要 + error 声明内核从未变更。
func TestNvmetMutationZeroEffectRefusalSkipsPersistence(t *testing.T) {
	var runs []SpawnPlan
	runner := RunnerFunc(func(_ context.Context, plan SpawnPlan) (Invocation, error) {
		runs = append(runs, plan)
		return Invocation{ExitCode: 0}, nil
	})
	refusal := errs.E(errs.CodeDependencyBlocked, "configfs refused the create before any change", "reason", ReasonNvmetConfigUnverified)
	seq, err := nvmetMutation("/usr/sbin/nvmetcli", "/etc/nvmet/config.json",
		func() (NvmetTargetFacts, sequenceOutcome, error) {
			return NvmetTargetFacts{}, sequenceOutcome{}, refusal
		},
		func() (NvmetTargetFacts, error) { return NvmetTargetFacts{}, nil },
		func(NvmetTargetFacts) bool { return true })
	if err != nil {
		t.Fatalf("build sequence: %v", err)
	}
	server := &Server{cfg: ServerConfig{Runner: runner}}
	if _, err := server.execute(seq); !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("zero-effect refusal = %v, want DEPENDENCY_BLOCKED", err)
	}
	if len(runs) != 0 {
		t.Fatalf("persistence ran %d times for a zero-effect refusal; a refusal must never rewrite the snapshot", len(runs))
	}
}
