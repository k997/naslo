package helper

// storage.agg 动作族的钉测（naslo-tr4p）：类规格绑定（工具缺席=动作不注
// 册）、payload 词形/证据形状、类白名单门（与 executil 同一策略函数形状）、
// 效应类成员盘二次核验门（format/wipe 同一道 gateBlockTarget，只读事实缝
// 注入 fixture 复用）、结局交付型的三态（经真实服务端 + 假 runner：观察
// 到的任意退出码按结果交付、效应类死亡 UNCERTAIN、只读类死亡 FAILED、
// spawn 失败 FAILED、截断按捕获契约标记）。

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/executil"
)

// aggEntry 取已注册动作;缺席即测试错误。
func aggEntry(t *testing.T, r *Registry, action string) actionEntry {
	t.Helper()
	entry, ok := r.lookup(action)
	if !ok {
		t.Fatalf("action %s is not registered", action)
	}
	return entry
}

// mustJSON 渲染 payload 原文(prepare 的 wire 形状入口)。
func mustJSON(t *testing.T, v any) json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal payload: %v", err)
	}
	return raw
}

// aggTestClasses 构造两个类规格：一个效应类（非 cancel-safe，固定
// [-d <p> -m <p> <members...>] 词形——mkfs.btrfs 创建类的同构替身）与一
// 个只读类（cancel-safe，ExactArgs 词形——filesystem show 的同构替身）。
func aggTestClasses(t *testing.T, env *testEnv) []AggClass {
	t.Helper()
	mkfsPolicy := func(args []string) error {
		if len(args) < 5 || args[0] != "-d" || args[2] != "-m" || args[1] != args[3] {
			return fmt.Errorf("argv must be [-d <profile> -m <profile> <devices...>], got %q", args)
		}
		for _, a := range args[4:] {
			if strings.HasPrefix(a, "-") {
				return fmt.Errorf("member positions accept no options (zero-flag red line), got %q", a)
			}
		}
		return nil
	}
	return []AggClass{
		{
			Name: "test.agg.mkfs", Bin: fakeTool(t, env.Tools, "mkfs.test"),
			Args: mkfsPolicy, Timeout: time.Minute, CancelSafe: false,
		},
		{
			Name: "test.agg.show", Bin: fakeTool(t, env.Tools, "btrfs.test"),
			Args: executil.ExactArgs("filesystem", "show", "--raw"), Timeout: 15 * time.Second, CancelSafe: true,
		},
	}
}

// aggNoopRunner 是装配错误类测试的 spawn 缝替身（本批错误断言不触达
// spawn；围栏读回腿的替身按用例单独注入）。
var aggNoopRunner = RunnerFunc(func(context.Context, SpawnPlan) (Invocation, error) {
	return Invocation{}, nil
})

// registerAggForTest 在干净注册表上登记聚合族并起真服务端;tools为零值
// AggTools 时用缺省类集（无挂载围栏）。
func registerAggForTest(t *testing.T, tools AggTools) (*Server, *testEnv) {
	t.Helper()
	env := newTestEnv(t)
	if tools.Classes == nil {
		tools.Classes = aggTestClasses(t, env)
	}
	if tools.Runner == nil {
		tools.Runner = env.Runner
	}
	r := NewRegistry()
	registered, err := r.RegisterAggFamily(tools)
	if err != nil {
		t.Fatalf("register agg family: %v", err)
	}
	want := len(tools.Classes)
	if len(registered) != want {
		t.Fatalf("registered = %v, want every class bound", registered)
	}
	srv, err := Serve(ServerConfig{
		SocketPath: filepath.Join(env.Dir, "helper.sock"),
		AllowUIDs:  []int{os.Getuid()},
		Registry:   r,
		Runner:     env.Runner,
		Audit:      func(string) {},
	})
	if err != nil {
		t.Fatalf("Serve: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	return srv, env
}

// aggMountTestClasses 构造 mergerfs 挂载类的同构替身（naslo-z24k）：
// argv = [-o allow_other,default_permissions,fsname=<身份> <分支表> <挂载点>]，
// 效应类；argv 无 by-id/by-path 引用，成员证据门空转——生产
// mergerfs.mount.fuse 的形状（尾部参数是挂载点）。
func aggMountTestClasses(t *testing.T, env *testEnv) []AggClass {
	t.Helper()
	fusePolicy := func(args []string) error {
		if len(args) != 4 || args[0] != "-o" {
			return fmt.Errorf("argv must be [-o <opts> <branches> <mountpoint>], got %q", args)
		}
		if !strings.HasPrefix(args[1], "allow_other,default_permissions,fsname=") {
			return fmt.Errorf("options must carry the pinned prefix, got %q", args[1])
		}
		for _, b := range strings.Split(args[2], ":") {
			if !strings.HasPrefix(b, "/") {
				return fmt.Errorf("branch %q must be absolute", b)
			}
		}
		if !strings.HasPrefix(args[3], "/") {
			return fmt.Errorf("mountpoint %q must be absolute", args[3])
		}
		return nil
	}
	return []AggClass{{
		Name: "test.agg.fuse", Bin: fakeTool(t, env.Tools, "mergerfs.test"),
		Args: fusePolicy, Timeout: time.Minute, CancelSafe: false,
	}}
}

// aggFuseArgv 渲染一个词表内合法的 mergerfs 形状 argv（挂载点可变）。
func aggFuseArgv(mountpoint string) []string {
	return []string{"-o", "allow_other,default_permissions,fsname=agg-identity",
		"/srv/spaces/pool-a:/srv/spaces/pool-b", mountpoint}
}

// TestAggFamilyMountpointFence 钉 naslo-z24k 的挂载点围栏：argv 尾参是
// 挂载点的类（mergerfs 形状）注册期钉管理挂载根后，尾参必须严格位于根
// 内且非既有挂载点——被攻破的调用方（已过 SO_PEERCRED 身份门的 nasd）
// 不能令 root 把 FUSE 挂到 /etc 等任意宿主目录遮蔽系统状态。红测证据
// （修复前）：mountpoint=/etc 以词表内 argv 通过全部既有门直接 spawn
// （err = nil），/tmp/red-z24k.txt 逐字。
func TestAggFamilyMountpointFence(t *testing.T) {
	const fuseClass = "test.agg.fuse"
	fence := map[string][]string{fuseClass: {"/srv/spaces"}}
	registerFenced := func(t *testing.T) *Registry {
		t.Helper()
		env := newTestEnv(t)
		r := NewRegistry()
		if _, err := r.RegisterAggFamily(AggTools{
			Classes: aggMountTestClasses(t, env), MountRoots: fence,
		}); err != nil {
			t.Fatalf("register fenced family: %v", err)
		}
		return r
	}
	action := AggActionName(fuseClass)
	assertRefused := func(t *testing.T, err error, reason string) {
		t.Helper()
		var e *errs.Error
		if !errors.As(err, &e) || e.Code != CodeHelperGateRefused {
			t.Fatalf("err = %v, want %s", err, CodeHelperGateRefused)
		}
		if reason != "" && e.Details["reason"] != reason {
			t.Fatalf("reason = %q, want %q", e.Details["reason"], reason)
		}
	}

	t.Run("mountpoint=/etc is refused with zero spawn", func(t *testing.T) {
		classes := aggMountTestClasses(t, newTestEnv(t))
		srv, senv := registerAggForTest(t, AggTools{Classes: classes, MountRoots: fence})
		client := NewClient(srv.SocketPath())
		_, err := client.Call(context.Background(), action, AggPayload{
			Class: fuseClass, Argv: aggFuseArgv("/etc"),
		})
		assertRefused(t, err, ReasonTargetNotManaged)
		if spawns := len(senv.Runner.recorded()); spawns != 0 {
			t.Fatalf("spawned %d times; a gate refusal must never spawn", spawns)
		}
	})
	t.Run("dot-dot traversal out of the roots is refused", func(t *testing.T) {
		// Clean("/srv/spaces/../etc") = /srv/etc：词形在根前缀之外。
		_, err := aggEntry(t, registerFenced(t), action).prepare(mustJSON(t, AggPayload{
			Class: fuseClass, Argv: aggFuseArgv("/srv/spaces/../etc"),
		}))
		assertRefused(t, err, ReasonTargetNotManaged)
	})
	t.Run("the root itself is refused (mountpoints land strictly inside)", func(t *testing.T) {
		_, err := aggEntry(t, registerFenced(t), action).prepare(mustJSON(t, AggPayload{
			Class: fuseClass, Argv: aggFuseArgv("/srv/spaces"),
		}))
		assertRefused(t, err, ReasonTargetNotManaged)
	})
	t.Run("a legal mountpoint inside the roots passes and plans the spawn", func(t *testing.T) {
		// 临时根驱动的围栏(naslo-bnhsa):不再指向 /srv/spaces 固定词形——
		// 围栏腿现在真实 Lstat/ReadDir 目标,固定词形会把测试耦合到宿主是否
		// 恰好存在该路径(空目录放行、非空即红)。临时根内自造空目录,判定
		// 自包含。
		root := t.TempDir()
		mp := filepath.Join(root, "space-a")
		if err := os.Mkdir(mp, 0o755); err != nil {
			t.Fatalf("mkdir mountpoint: %v", err)
		}
		env := newTestEnv(t)
		r := NewRegistry()
		if _, err := r.RegisterAggFamily(AggTools{
			Classes:    aggMountTestClasses(t, env),
			MountRoots: map[string][]string{fuseClass: {root}},
		}); err != nil {
			t.Fatalf("register fenced family: %v", err)
		}
		eff, err := aggEntry(t, r, action).prepare(mustJSON(t, AggPayload{
			Class: fuseClass, Argv: aggFuseArgv(mp),
		}))
		if err != nil {
			t.Fatalf("prepare: %v", err)
		}
		if eff.spawn == nil || eff.spawn.Deliver == nil {
			t.Fatalf("effect = %+v, want a deliver spawn", eff)
		}
	})
	t.Run("a pre-planted leaf symlink inside the roots is refused with zero spawn (naslo-bnhsa)", func(t *testing.T) {
		// 修复前红测:围栏纯词法(pathInManagedRoots+mountinfo 词形),根内
		// 预置符号链接两腿全过,mergerfs 以 root 挂到解析落点(/etc 等)。
		root := t.TempDir()
		slink := filepath.Join(root, "escape")
		if err := os.Symlink("/etc", slink); err != nil {
			t.Fatalf("plant symlink: %v", err)
		}
		env := newTestEnv(t)
		srv, senv := registerAggForTest(t, AggTools{
			Classes:    aggMountTestClasses(t, env),
			MountRoots: map[string][]string{fuseClass: {root}},
		})
		client := NewClient(srv.SocketPath())
		_, err := client.Call(context.Background(), action, AggPayload{
			Class: fuseClass, Argv: aggFuseArgv(slink),
		})
		assertRefused(t, err, ReasonTargetSymlink)
		if spawns := len(senv.Runner.recorded()); spawns != 0 {
			t.Fatalf("spawned %d times; a gate refusal must never spawn", spawns)
		}
	})
	t.Run("a non-directory mountpoint inside the roots is refused", func(t *testing.T) {
		root := t.TempDir()
		notDir := filepath.Join(root, "not-a-dir")
		if err := os.WriteFile(notDir, []byte("x"), 0o644); err != nil {
			t.Fatalf("plant regular file: %v", err)
		}
		env := newTestEnv(t)
		r := NewRegistry()
		if _, err := r.RegisterAggFamily(AggTools{
			Classes:    aggMountTestClasses(t, env),
			MountRoots: map[string][]string{fuseClass: {root}},
		}); err != nil {
			t.Fatalf("register fenced family: %v", err)
		}
		_, err := aggEntry(t, r, action).prepare(mustJSON(t, AggPayload{
			Class: fuseClass, Argv: aggFuseArgv(notDir),
		}))
		assertRefused(t, err, ReasonTargetNotDirectory)
	})
	t.Run("a mountpoint holding content inside the roots is refused (shadowing)", func(t *testing.T) {
		root := t.TempDir()
		full := filepath.Join(root, "occupied")
		if err := os.MkdirAll(filepath.Join(full, "inner"), 0o755); err != nil {
			t.Fatalf("mkdir occupied mountpoint: %v", err)
		}
		env := newTestEnv(t)
		r := NewRegistry()
		if _, err := r.RegisterAggFamily(AggTools{
			Classes:    aggMountTestClasses(t, env),
			MountRoots: map[string][]string{fuseClass: {root}},
		}); err != nil {
			t.Fatalf("register fenced family: %v", err)
		}
		_, err := aggEntry(t, r, action).prepare(mustJSON(t, AggPayload{
			Class: fuseClass, Argv: aggFuseArgv(full),
		}))
		assertRefused(t, err, ReasonTargetShadowsContent)
	})
	t.Run("a target already in mountinfo is refused (shadowing)", func(t *testing.T) {
		root := t.TempDir()
		mp := filepath.Join(root, "space-a")
		if err := os.Mkdir(mp, 0o755); err != nil {
			t.Fatalf("mkdir mountpoint: %v", err)
		}
		prev := mountTable
		mountTable = func() ([]byte, error) {
			return []byte(fmt.Sprintf("36 35 0:42 / %s fuse.mergerfs rw 0 0 - 0:0 none rw\n", mp)), nil
		}
		t.Cleanup(func() { mountTable = prev })
		env := newTestEnv(t)
		r := NewRegistry()
		if _, err := r.RegisterAggFamily(AggTools{
			Classes:    aggMountTestClasses(t, env),
			MountRoots: map[string][]string{fuseClass: {root}},
		}); err != nil {
			t.Fatalf("register fenced family: %v", err)
		}
		_, err := aggEntry(t, r, action).prepare(mustJSON(t, AggPayload{
			Class: fuseClass, Argv: aggFuseArgv(mp),
		}))
		assertRefused(t, err, ReasonTargetShadowedMount)
	})
	t.Run("unreadable mount state is refused (fail-closed)", func(t *testing.T) {
		root := t.TempDir()
		mp := filepath.Join(root, "space-a")
		if err := os.Mkdir(mp, 0o755); err != nil {
			t.Fatalf("mkdir mountpoint: %v", err)
		}
		prev := mountTable
		mountTable = func() ([]byte, error) { return nil, errors.New("eio") }
		t.Cleanup(func() { mountTable = prev })
		env := newTestEnv(t)
		r := NewRegistry()
		if _, err := r.RegisterAggFamily(AggTools{
			Classes:    aggMountTestClasses(t, env),
			MountRoots: map[string][]string{fuseClass: {root}},
		}); err != nil {
			t.Fatalf("register fenced family: %v", err)
		}
		_, err := aggEntry(t, r, action).prepare(mustJSON(t, AggPayload{
			Class: fuseClass, Argv: aggFuseArgv(mp),
		}))
		assertRefused(t, err, ReasonStateUnreadable)
	})
	t.Run("a fenced class with an empty root list is not registered (honest absence)", func(t *testing.T) {
		env := newTestEnv(t)
		r := NewRegistry()
		registered, err := r.RegisterAggFamily(AggTools{
			Classes:    aggMountTestClasses(t, env),
			MountRoots: map[string][]string{fuseClass: nil}, // 部署未点名管理挂载根
		})
		if err != nil {
			t.Fatalf("register: %v", err)
		}
		if len(registered) != 0 {
			t.Fatalf("registered = %v, want the mount class left unregistered (无围栏的挂载面不开放)", registered)
		}
		if _, ok := r.lookup(action); ok {
			t.Fatal("the fenced action must not be registered without roots")
		}
	})
	t.Run("a relative mount root is a boot refusal", func(t *testing.T) {
		env := newTestEnv(t)
		r := NewRegistry()
		_, err := r.RegisterAggFamily(AggTools{
			Classes:    aggMountTestClasses(t, env),
			MountRoots: map[string][]string{fuseClass: {"srv/spaces"}},
		})
		if !errs.Is(err, CodeHelperConfigInvalid) {
			t.Fatalf("err = %v, want %s (relative fence root is a config shape error)", err, CodeHelperConfigInvalid)
		}
	})
	t.Run("unfenced classes keep registering without the mount gate", func(t *testing.T) {
		// 围栏是类可选的：表外的块设备类不因别的类带围栏而改变注册或
		// 门面（gate 不能强迫 btrfs/mdadm/lvm 过挂载门）。
		env := newTestEnv(t)
		r := NewRegistry()
		registered, err := r.RegisterAggFamily(AggTools{
			Classes:    aggTestClasses(t, env),
			MountRoots: fence, // 只点名 fuse 类；mkfs/show 类不在表内
		})
		if err != nil {
			t.Fatalf("register: %v", err)
		}
		if len(registered) != 2 {
			t.Fatalf("registered = %v, want both block classes bound", registered)
		}
	})
}

func TestAggFamilyRegistration(t *testing.T) {
	t.Run("missing tool leaves the action unregistered", func(t *testing.T) {
		env := newTestEnv(t)
		classes := aggTestClasses(t, env)
		classes[1].Bin = filepath.Join(env.Tools, "absent-binary")
		r := NewRegistry()
		registered, err := r.RegisterAggFamily(AggTools{Runner: aggNoopRunner, Classes: classes})
		if err != nil {
			t.Fatalf("register: %v", err)
		}
		if len(registered) != 1 || registered[0] != AggActionName("test.agg.mkfs") {
			t.Fatalf("registered = %v, want only the class whose tool exists", registered)
		}
	})
	t.Run("runner seam missing with a live probe leg is a boot refusal", func(t *testing.T) {
		// 围栏 + 探针类在场 = 探针腿真会执行；此刻缝缺席是装配不完整。
		// 无围栏的 agg 族不需要探针腿，不因缝缺席拒绝（无关部署不被卡）。
		env := newTestEnv(t)
		r := NewRegistry()
		probe := AggClass{Name: "test.probe", Bin: fakeTool(t, env.Tools, "t0"),
			Args: func([]string) error { return nil }, Timeout: time.Second, CancelSafe: true}
		_, err := r.RegisterAggFamily(AggTools{
			Classes: []AggClass{probe},
			DatasetFence: &AggDatasetFence{
				CreateClass: "test.create", MountClass: "test.mount",
				ProbeClass: probe.Name, Roots: []string{t.TempDir()},
			},
		})
		if !errs.Is(err, CodeHelperConfigInvalid) {
			t.Fatalf("err = %v, want %s (runner seam required for the probe leg; naslo-yxcjw)", err, CodeHelperConfigInvalid)
		}
	})
	t.Run("relative tool path is a boot refusal", func(t *testing.T) {
		r := NewRegistry()
		_, err := r.RegisterAggFamily(AggTools{Runner: aggNoopRunner, Classes: []AggClass{{Name: "x", Bin: "relative/tool",
			Args: executil.ExactArgs("a"), Timeout: time.Second}}})
		if !errs.Is(err, CodeHelperConfigInvalid) {
			t.Fatalf("err = %v, want %s (PATH is never consulted)", err, CodeHelperConfigInvalid)
		}
	})
	t.Run("class spec without argv policy or budget is a boot refusal", func(t *testing.T) {
		env := newTestEnv(t)
		r := NewRegistry()
		if _, err := r.RegisterAggFamily(AggTools{Runner: aggNoopRunner, Classes: []AggClass{{Name: "x",
			Bin: fakeTool(t, env.Tools, "t1"), Timeout: time.Second}}}); !errs.Is(err, CodeHelperConfigInvalid) {
			t.Fatalf("err = %v, want %s (argv policy required)", err, CodeHelperConfigInvalid)
		}
		if _, err := r.RegisterAggFamily(AggTools{Runner: aggNoopRunner, Classes: []AggClass{{Name: "x",
			Bin: fakeTool(t, env.Tools, "t2"), Args: executil.ExactArgs("a")}}}); !errs.Is(err, CodeHelperConfigInvalid) {
			t.Fatalf("err = %v, want %s (timeout required)", err, CodeHelperConfigInvalid)
		}
	})
	t.Run("action names derive from the class names", func(t *testing.T) {
		if got, want := AggActionName("btrfs.mkfs.fs"), "storage.agg.btrfs.mkfs.fs"; got != want {
			t.Fatalf("AggActionName = %q, want %q", got, want)
		}
	})
}

// aggWorld 是效应类成员门的 happy-path 世界：两块空白盘（8:16/8:32），
// 无挂载无交换。uevent 叶子给出内核规范名（8:16→sdb、8:32→sdc）——
// naslo-ff01 起 spawn argv 的成员词形由它派生。
func aggWorld() *worldFixture {
	return &worldFixture{
		sysfs: map[string]map[string]string{
			"8:16": {"size": "16777216", "device/serial": "NASDISK1",
				"uevent": "MAJOR=8\nMINOR=16\nDEVNAME=sdb\n"},
			"8:32": {"size": "16777216", "device/serial": "NASDISK2",
				"uevent": "MAJOR=8\nMINOR=32\nDEVNAME=sdc\n"},
		},
		mountinfo: "",
		swaps:     "Filename\t\t\tType\t\tSize\tUsed\tPriority\n",
		nodes: map[string]fakeFileInfo{
			"/dev/disk/by-id/wwn-A": {name: "wwn-A", mode: os.ModeDevice | 0o660, rdev: majorMinorToRdev(8, 16)},
			"/dev/disk/by-id/wwn-B": {name: "wwn-B", mode: os.ModeDevice | 0o660, rdev: majorMinorToRdev(8, 32)},
		},
		symlinks: map[string]string{},
	}
}

func aggMembers() []AggMember {
	return []AggMember{
		{Device: "/dev/disk/by-id/wwn-A", MajorMinor: "8:16", SizeBytes: 16777216 * 512, Serial: "NASDISK1"},
		{Device: "/dev/disk/by-id/wwn-B", MajorMinor: "8:32", SizeBytes: 16777216 * 512, Serial: "NASDISK2"},
	}
}

func TestAggFamilyPayloadValidation(t *testing.T) {
	env := newTestEnv(t)
	r := NewRegistry()
	if _, err := r.RegisterAggFamily(AggTools{Classes: aggTestClasses(t, env)}); err != nil {
		t.Fatalf("register: %v", err)
	}
	mkfsAction := AggActionName("test.agg.mkfs")
	showAction := AggActionName("test.agg.show")
	validArgv := []string{"-d", "raid1", "-m", "raid1",
		"/dev/disk/by-id/wwn-A", "/dev/disk/by-id/wwn-B"}
	assertGate := func(t *testing.T, err error, reason string) {
		t.Helper()
		var e *errs.Error
		if !errors.As(err, &e) || e.Code != CodeHelperGateRefused {
			t.Fatalf("err = %v, want %s", err, CodeHelperGateRefused)
		}
		if e.Details["reason"] != reason {
			t.Fatalf("reason = %q, want %q", e.Details["reason"], reason)
		}
	}

	t.Run("class mismatch is refused", func(t *testing.T) {
		_, err := aggEntry(t, r, mkfsAction).prepare(mustJSON(t, AggPayload{
			Class: "other.class", Argv: validArgv, Members: aggMembers(),
		}))
		assertGate(t, err, ReasonAggClassMismatch)
	})
	t.Run("empty argv is refused", func(t *testing.T) {
		_, err := aggEntry(t, r, showAction).prepare(mustJSON(t, AggPayload{
			Class: "test.agg.show", Argv: nil,
		}))
		assertGate(t, err, ReasonAggMemberEvidenceMismatch)
	})
	t.Run("malformed member evidence is refused", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			mut  func(*AggMember)
			want string
		}{
			{"kernel-name device", func(m *AggMember) { m.Device = "/dev/sda" }, ReasonAggMemberEvidenceMismatch},
			{"at-sign in device", func(m *AggMember) { m.Device = "/dev/disk/by-id/a@b" }, ReasonPathForbiddenChars},
			{"bad majorMinor", func(m *AggMember) { m.MajorMinor = "eight" }, ReasonAggMemberEvidenceMismatch},
			{"zero size", func(m *AggMember) { m.SizeBytes = 0 }, ReasonAggMemberEvidenceMismatch},
		} {
			t.Run(tc.name, func(t *testing.T) {
				members := aggMembers()
				tc.mut(&members[0])
				_, err := aggEntry(t, r, mkfsAction).prepare(mustJSON(t, AggPayload{
					Class: "test.agg.mkfs", Argv: validArgv, Members: members,
				}))
				assertGate(t, err, tc.want)
			})
		}
	})
	t.Run("duplicate evidence rows are refused", func(t *testing.T) {
		members := aggMembers()
		members[1] = members[0]
		_, err := aggEntry(t, r, mkfsAction).prepare(mustJSON(t, AggPayload{
			Class: "test.agg.mkfs", Argv: validArgv, Members: members,
		}))
		assertGate(t, err, ReasonAggMemberEvidenceMismatch)
	})
	t.Run("read-only class refuses member evidence", func(t *testing.T) {
		_, err := aggEntry(t, r, showAction).prepare(mustJSON(t, AggPayload{
			Class: "test.agg.show", Argv: []string{"filesystem", "show", "--raw"},
			Members: aggMembers(),
		}))
		assertGate(t, err, ReasonAggMemberEvidenceMismatch)
	})
}

func TestAggFamilyGates(t *testing.T) {
	env := newTestEnv(t)
	r := NewRegistry()
	if _, err := r.RegisterAggFamily(AggTools{Classes: aggTestClasses(t, env)}); err != nil {
		t.Fatalf("register: %v", err)
	}
	mkfsAction := AggActionName("test.agg.mkfs")
	validArgv := []string{"-d", "raid1", "-m", "raid1",
		"/dev/disk/by-id/wwn-A", "/dev/disk/by-id/wwn-B"}

	t.Run("argv outside the class whitelist is refused pre-spawn", func(t *testing.T) {
		_, err := aggEntry(t, r, mkfsAction).prepare(mustJSON(t, AggPayload{
			Class: "test.agg.mkfs",
			Argv:  []string{"-d", "raid1", "-m", "raid0", "/dev/disk/by-id/wwn-A"},
			Members: []AggMember{
				{Device: "/dev/disk/by-id/wwn-A", MajorMinor: "8:16", SizeBytes: 1},
			},
		}))
		var e *errs.Error
		if !errors.As(err, &e) || e.Code != CodeHelperGateRefused ||
			e.Details["reason"] != ReasonArgvRejected {
			t.Fatalf("err = %v, want %s/%s", err, CodeHelperGateRefused, ReasonArgvRejected)
		}
	})
	t.Run("a forced-flag argv is refused by the same whitelist shape", func(t *testing.T) {
		_, err := aggEntry(t, r, mkfsAction).prepare(mustJSON(t, AggPayload{
			Class:   "test.agg.mkfs",
			Argv:    []string{"-d", "raid1", "-m", "raid1", "-f", "/dev/disk/by-id/wwn-A", "/dev/disk/by-id/wwn-B"},
			Members: aggMembers(),
		}))
		var e *errs.Error
		if !errors.As(err, &e) || e.Code != CodeHelperGateRefused || e.Details["reason"] != ReasonArgvRejected {
			t.Fatalf("err = %v, want the whitelist refusal (零强制旗标红线)", err)
		}
	})
	t.Run("evidence set must coincide with the argv device refs", func(t *testing.T) {
		members := aggMembers()
		restore := members[1:2]
		world := aggWorld()
		world.install(t)
		_, err := aggEntry(t, r, mkfsAction).prepare(mustJSON(t, AggPayload{
			Class: "test.agg.mkfs", Argv: validArgv, Members: restore,
		}))
		var e *errs.Error
		if !errors.As(err, &e) || e.Code != CodeHelperGateRefused ||
			e.Details["reason"] != ReasonAggMemberEvidenceMismatch {
			t.Fatalf("err = %v, want %s/%s (少报一个成员)", err, CodeHelperGateRefused, ReasonAggMemberEvidenceMismatch)
		}
	})
	t.Run("per-member identity re-verification runs the shared gate", func(t *testing.T) {
		world := aggWorld()
		// 第二块盘的世界变了:容量与证据不符 → TARGET_IDENTITY_MISMATCH。
		world.sysfs["8:32"]["size"] = "8388608"
		world.install(t)
		_, err := aggEntry(t, r, mkfsAction).prepare(mustJSON(t, AggPayload{
			Class: "test.agg.mkfs", Argv: validArgv, Members: aggMembers(),
		}))
		assertGateRefusal(t, err, ReasonTargetIdentityMismatch)
	})
	// naslo-34lz 钉测:机制直接钉(非先红后绿)——gateAggMembers 把成员
	// serial 透传进共享 gateBlockTarget,失配拒绝是既有行为(format 族
	// actions_format_test.go「serial mismatch refuses」同门已钉);本票缺
	// 陷在 nasd 侧证据不携带 serial 使该腿空转,helper 侧钉测只防本族透
	// 传面回归。
	t.Run("member serial mismatch is a typed refusal, not a vacuous leg", func(t *testing.T) {
		world := aggWorld()
		// 换盘竞态的世界:8:16 现在是另一块盘(同容量、同 major:minor、
		// 不同 serial)→ TARGET_IDENTITY_MISMATCH。
		world.sysfs["8:16"]["device/serial"] = "SWAPPED-DISK"
		world.install(t)
		_, err := aggEntry(t, r, mkfsAction).prepare(mustJSON(t, AggPayload{
			Class: "test.agg.mkfs", Argv: validArgv, Members: aggMembers(),
		}))
		assertGateRefusal(t, err, ReasonTargetIdentityMismatch)
	})
	t.Run("a mounted member is refused (closure in use)", func(t *testing.T) {
		world := aggWorld()
		world.mountinfo = "36 35 8:16 / /mnt/x ext4 rw 0 0 - 8:16 /dev/sdb rw\n"
		world.install(t)
		_, err := aggEntry(t, r, mkfsAction).prepare(mustJSON(t, AggPayload{
			Class: "test.agg.mkfs", Argv: validArgv, Members: aggMembers(),
		}))
		assertGateRefusal(t, err, ReasonTargetInUse)
	})
	t.Run("matching world passes the gate and plans the deliver spawn", func(t *testing.T) {
		aggWorld().install(t)
		eff, err := aggEntry(t, r, mkfsAction).prepare(mustJSON(t, AggPayload{
			Class: "test.agg.mkfs", Argv: validArgv, Members: aggMembers(),
		}))
		if err != nil {
			t.Fatalf("prepare: %v", err)
		}
		if eff.spawn == nil || eff.spawn.Deliver == nil {
			t.Fatalf("effect = %+v, want a deliver spawn", eff)
		}
		if !eff.spawn.Deliver.UncertainOnSignal {
			t.Fatal("destructive class must fold a signal death into UNCERTAIN")
		}
		if !strings.HasSuffix(eff.spawn.Tool, "mkfs.test") || !filepath.IsAbs(eff.spawn.Tool) {
			t.Fatalf("tool = %q, want the class's absolute binary", eff.spawn.Tool)
		}
		if eff.spawn.Timeout != time.Minute {
			t.Fatalf("timeout = %v, want the class budget", eff.spawn.Timeout)
		}
		// 成员设备词三腿单源（naslo-ff01）：by-id 引用只作定位输入，spawn
		// argv 的成员词重渲染为内核规范名（aggWorld 的 uevent）。
		wantArgv := []string{"-d", "raid1", "-m", "raid1", "/dev/sdb", "/dev/sdc"}
		if fmt.Sprint(eff.spawn.Args) != fmt.Sprint(wantArgv) {
			t.Fatalf("args = %q, want the canonical member rendering %q", eff.spawn.Args, wantArgv)
		}
	})
}

// TestAggArgvSingleSource（naslo-ff01）：效应类成员设备词的单源渲染。
// payload 的 by-id/by-path 成员引用只作定位输入——成员门（gateAggMembers）
// 跟随解析核 rdev；spawn argv 里的成员设备词一律按成员证据的 major:minor
// 由 canonicalDevice 重渲染为内核规范名，调用方可控字符串永不进 exec
// argv（窗口内把 by-id symlink 换靶系统盘改变不了效应落点）。红测（修
// 前）：by-id 引用过成员门后 spawn argv 逐字携带原文；逐字 FAIL 见
// /tmp/red-ff01.txt。
func TestAggArgvSingleSource(t *testing.T) {
	env := newTestEnv(t)
	r := NewRegistry()
	if _, err := r.RegisterAggFamily(AggTools{Classes: aggTestClasses(t, env)}); err != nil {
		t.Fatalf("register agg family: %v", err)
	}
	entry, ok := r.lookup(AggActionName("test.agg.mkfs"))
	if !ok {
		t.Fatalf("action %s is not registered", AggActionName("test.agg.mkfs"))
	}
	payload := AggPayload{
		Class:   "test.agg.mkfs",
		Argv:    []string{"-d", "raid1", "-m", "raid1", "/dev/disk/by-id/wwn-A", "/dev/disk/by-id/wwn-B"},
		Members: aggMembers(),
	}
	wantArgv := []string{"-d", "raid1", "-m", "raid1", "/dev/sdb", "/dev/sdc"}

	t.Run("member refs render the canonical kernel names in the spawn argv", func(t *testing.T) {
		aggWorld().install(t)
		eff, err := entry.prepare(mustJSON(t, payload))
		if err != nil {
			t.Fatalf("prepare: %v", err)
		}
		if eff.spawn == nil || eff.spawn.Deliver == nil {
			t.Fatalf("effect = %+v, want a deliver spawn", eff)
		}
		for _, a := range eff.spawn.Args {
			if a == "/dev/disk/by-id/wwn-A" || a == "/dev/disk/by-id/wwn-B" {
				t.Fatalf("spawn argv %v carries the caller word form %q: member refs must be re-rendered as sysfs canonical names, not re-resolved as caller strings", eff.spawn.Args, a)
			}
		}
		if fmt.Sprint(eff.spawn.Args) != fmt.Sprint(wantArgv) {
			t.Fatalf("spawn argv = %v, want the canonical rendering %v", eff.spawn.Args, wantArgv)
		}
	})
	t.Run("member uevent unreadable refuses fail-closed with zero spawn", func(t *testing.T) {
		world := aggWorld()
		delete(world.sysfs["8:32"], "uevent")
		world.install(t)
		_, err := entry.prepare(mustJSON(t, payload))
		assertGateRefusal(t, err, ReasonStateUnreadable)
	})
}

func TestAggFamilyDeliversOutcomes(t *testing.T) {
	srv, env := registerAggForTest(t, AggTools{})
	client := NewClient(srv.SocketPath())
	ctx := context.Background()
	aggWorld().install(t)
	mkfsAction := AggActionName("test.agg.mkfs")
	showAction := AggActionName("test.agg.show")
	validArgv := []string{"-d", "raid1", "-m", "raid1",
		"/dev/disk/by-id/wwn-A", "/dev/disk/by-id/wwn-B"}
	showArgv := []string{"filesystem", "show", "--raw"}
	decode := func(t *testing.T, raw json.RawMessage) AggResult {
		t.Helper()
		var out AggResult
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatalf("decode result: %v", err)
		}
		return out
	}

	t.Run("an observed non-zero exit is a delivered outcome, not a refusal", func(t *testing.T) {
		env.Runner.inv = Invocation{ExitCode: 1, StderrTail: " ERROR: target is busy", StdoutTail: "stdout line"}
		raw, err := client.Call(ctx, mkfsAction, AggPayload{Class: "test.agg.mkfs", Argv: validArgv, Members: aggMembers()})
		if err != nil {
			t.Fatalf("call: %v", err)
		}
		out := decode(t, raw)
		if out.ExitCode != 1 || out.Stderr != " ERROR: target is busy" || out.Stdout != "stdout line" {
			t.Fatalf("result = %+v, want the observed outcome verbatim", out)
		}
		plan := env.Runner.recorded()[len(env.Runner.recorded())-1]
		if !plan.CaptureStdout {
			t.Fatal("deliver mode must capture stdout")
		}
		if plan.Timeout != time.Minute {
			t.Fatalf("plan timeout = %v, want the class budget", plan.Timeout)
		}
	})
	t.Run("truncation marks surface in the result", func(t *testing.T) {
		env.Runner.inv = Invocation{ExitCode: 0, StdoutTail: StdoutTruncatedMark + "…rest"}
		raw, err := client.Call(ctx, showAction, AggPayload{Class: "test.agg.show", Argv: showArgv})
		if err != nil {
			t.Fatalf("call: %v", err)
		}
		if out := decode(t, raw); !out.StdoutTruncated {
			t.Fatalf("result = %+v, want StdoutTruncated", out)
		}
	})
	t.Run("a killed destructive class is UNCERTAIN", func(t *testing.T) {
		env.Runner.inv = Invocation{Signaled: true, Signal: "killed"}
		_, err := client.Call(ctx, mkfsAction, AggPayload{Class: "test.agg.mkfs", Argv: validArgv, Members: aggMembers()})
		var e *errs.Error
		if !errors.As(err, &e) || e.Code != CodeInvocationUncertain {
			t.Fatalf("err = %v, want %s (效应类死亡 = 副作用范围不可证)", err, CodeInvocationUncertain)
		}
	})
	t.Run("a killed read-only class is a terminal failure", func(t *testing.T) {
		env.Runner.inv = Invocation{Killed: true}
		_, err := client.Call(ctx, showAction, AggPayload{Class: "test.agg.show", Argv: showArgv})
		var e *errs.Error
		if !errors.As(err, &e) || e.Code != CodeInvocationFailed || e.Details["reason"] != ReasonAggDiedBeforeExit {
			t.Fatalf("err = %v, want %s/%s", err, CodeInvocationFailed, ReasonAggDiedBeforeExit)
		}
	})
	t.Run("an unharvestable state is UNCERTAIN", func(t *testing.T) {
		env.Runner.inv = Invocation{Uncertain: true, UncertainReason: "wait failed"}
		_, err := client.Call(ctx, showAction, AggPayload{Class: "test.agg.show", Argv: showArgv})
		var e *errs.Error
		if !errors.As(err, &e) || e.Code != CodeInvocationUncertain {
			t.Fatalf("err = %v, want %s", err, CodeInvocationUncertain)
		}
	})
	t.Run("a spawn failure is a terminal FAILED with the spawn reason", func(t *testing.T) {
		env.Runner.err = errors.New("fork/exec: no such file")
		_, err := client.Call(ctx, showAction, AggPayload{Class: "test.agg.show", Argv: showArgv})
		var e *errs.Error
		if !errors.As(err, &e) || e.Code != CodeInvocationFailed || e.Details["reason"] != ReasonSpawnFailed {
			t.Fatalf("err = %v, want %s/%s", err, CodeInvocationFailed, ReasonSpawnFailed)
		}
	})
	t.Run("gate refusals stay typed decisions", func(t *testing.T) {
		env.Runner.inv = Invocation{}
		// 缺成员证据的效应类呼叫 → AGG_MEMBER_EVIDENCE_MISMATCH,零 spawn。
		spawns := len(env.Runner.recorded())
		_, err := client.Call(ctx, mkfsAction, AggPayload{Class: "test.agg.mkfs", Argv: validArgv})
		var e *errs.Error
		if !errors.As(err, &e) || e.Code != CodeHelperGateRefused {
			t.Fatalf("err = %v, want %s", err, CodeHelperGateRefused)
		}
		if len(env.Runner.recorded()) != spawns {
			t.Fatal("a gate refusal must never spawn")
		}
	})
}

// TestAggFamilyDatasetFence 钉 naslo-mwf8q 的 zfs 数据集围栏：mountvocab
// 的盲挂禁令（词表={zfs}）对 agg 通道同样成立——数据集 create 的
// `-o mountpoint=` 值必须严格位于管理挂载根内（none 放行）；盲挂类
// （zfs mount <ds>）的落点由数据集属性决定，spawn 前经只读探针读回，
// 核在根内且过防遮蔽矩阵。红测证据（修复前）：create 携
// mountpoint=/etc 与盲挂外来池数据集以词表内 argv 通过全部既有门直接
// spawn，root 把攻击者可控数据集挂到任意绝对路径。
func TestAggFamilyDatasetFence(t *testing.T) {
	const (
		createClass = "test.agg.zfs.create.dataset"
		mountClass  = "test.agg.zfs.mount.dataset"
		probeClass  = "test.agg.zfs.get.read"
	)
	datasetClasses := func(t *testing.T, env *testEnv) []AggClass {
		t.Helper()
		createPolicy := func(args []string) error {
			if len(args) < 3 || args[0] != "create" || args[1] != "-o" || args[2] != "canmount=noauto" {
				return fmt.Errorf("argv must open with [create -o canmount=noauto], got %q", args)
			}
			return nil // 其余词形由真类白名单钉;本测试钉围栏不钉词表
		}
		mountPolicy := func(args []string) error {
			if len(args) != 2 || args[0] != "mount" || !strings.HasPrefix(args[1], "tank/") {
				return fmt.Errorf("argv must be [mount <tank/ds>], got %q", args)
			}
			return nil
		}
		probePolicy := func(args []string) error { return nil }
		return []AggClass{
			{Name: createClass, Bin: fakeTool(t, env.Tools, "zfs-create.test"),
				Args: createPolicy, Timeout: time.Minute, CancelSafe: false},
			{Name: mountClass, Bin: fakeTool(t, env.Tools, "zfs-mount.test"),
				Args: mountPolicy, Timeout: time.Minute, CancelSafe: false},
			{Name: probeClass, Bin: fakeTool(t, env.Tools, "zfs-get.test"),
				Args: probePolicy, Timeout: time.Minute, CancelSafe: true},
		}
	}
	// probeRunner 是属性读回腿的 spawn 缝替身（naslo-yxcjw）：探针经注入
	// Runner 执行，替身把 spawn 计划映射回旧读回缝的 (class, ds) 词形——
	// 错误原样上抛（gate 折 STATE_UNREADABLE），值进捕获的 stdout 尾。
	// 分发按子测安装的 probeFn 走（注册期拿到的 Runner 值不变，子测仍可
	// 在注册前置/后置替身；未安装即测试装配错误）。
	var probeFn func(class, ds string) (string, error)
	probeRunner := RunnerFunc(func(_ context.Context, plan SpawnPlan) (Invocation, error) {
		if probeFn == nil {
			return Invocation{}, errors.New("probe stub not installed (install probeStub before exercising the fence)")
		}
		class := plan.Tool
		ds := plan.Args[len(plan.Args)-1]
		v, err := probeFn(class, ds)
		if err != nil {
			return Invocation{}, err
		}
		return Invocation{ExitCode: 0, StdoutTail: v}, nil
	})
	probeStub := func(t *testing.T, fn func(class, ds string) (string, error)) {
		t.Helper()
		prev := probeFn
		probeFn = fn
		t.Cleanup(func() { probeFn = prev })
	}
	registerFenced := func(t *testing.T, root string, classes []AggClass) *Registry {
		t.Helper()
		r := NewRegistry()
		if _, err := r.RegisterAggFamily(AggTools{
			Runner:  probeRunner,
			Classes: classes,
			DatasetFence: &AggDatasetFence{
				CreateClass: createClass, MountClass: mountClass,
				ProbeClass: probeClass, Roots: []string{root},
			},
		}); err != nil {
			t.Fatalf("register fenced family: %v", err)
		}
		return r
	}
	assertRefused := func(t *testing.T, err error, reason string) {
		t.Helper()
		var e *errs.Error
		if !errors.As(err, &e) || e.Code != CodeHelperGateRefused {
			t.Fatalf("err = %v, want %s", err, CodeHelperGateRefused)
		}
		if e.Details["reason"] != reason {
			t.Fatalf("reason = %q, want %q", e.Details["reason"], reason)
		}
	}
	createArgv := func(mountpoint string) []string {
		return []string{"create", "-o", "canmount=noauto", "-o", "mountpoint=" + mountpoint,
			"-o", "sharenfs=off", "tank/ds-a"}
	}

	t.Run("create: mountpoint outside the roots is refused (blind-mount channel closed)", func(t *testing.T) {
		root := t.TempDir()
		env := newTestEnv(t)
		_, err := aggEntry(t, registerFenced(t, root, datasetClasses(t, env)), AggActionName(createClass)).
			prepare(mustJSON(t, AggPayload{Class: createClass, Argv: createArgv("/etc")}))
		assertRefused(t, err, ReasonTargetNotManaged)
	})
	t.Run("create: mountpoint=none passes (no landing point)", func(t *testing.T) {
		root := t.TempDir()
		env := newTestEnv(t)
		eff, err := aggEntry(t, registerFenced(t, root, datasetClasses(t, env)), AggActionName(createClass)).
			prepare(mustJSON(t, AggPayload{Class: createClass, Argv: createArgv("none")}))
		if err != nil {
			t.Fatalf("prepare: %v", err)
		}
		if eff.spawn == nil {
			t.Fatalf("effect = %+v, want a spawn", eff)
		}
	})
	t.Run("create: mountpoint inside the roots passes", func(t *testing.T) {
		root := t.TempDir()
		env := newTestEnv(t)
		mp := filepath.Join(root, "space-a")
		if err := os.Mkdir(mp, 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		eff, err := aggEntry(t, registerFenced(t, root, datasetClasses(t, env)), AggActionName(createClass)).
			prepare(mustJSON(t, AggPayload{Class: createClass, Argv: createArgv(mp)}))
		if err != nil {
			t.Fatalf("prepare: %v", err)
		}
		if eff.spawn == nil {
			t.Fatalf("effect = %+v, want a spawn", eff)
		}
	})
	t.Run("mount: probed landing point outside the roots is refused with zero spawn", func(t *testing.T) {
		root := t.TempDir()
		probeStub(t, func(_, _ string) (string, error) { return "/etc", nil })
		env := newTestEnv(t)
		srv, senv := registerAggForTest(t, AggTools{
			Runner:  probeRunner,
			Classes: datasetClasses(t, env),
			DatasetFence: &AggDatasetFence{CreateClass: createClass, MountClass: mountClass,
				ProbeClass: probeClass, Roots: []string{root}},
		})
		client := NewClient(srv.SocketPath())
		_, err := client.Call(context.Background(), AggActionName(mountClass), AggPayload{
			Class: mountClass, Argv: []string{"mount", "tank/ds-a"},
		})
		assertRefused(t, err, ReasonTargetNotManaged)
		if spawns := len(senv.Runner.recorded()); spawns != 0 {
			t.Fatalf("spawned %d times; a gate refusal must never spawn", spawns)
		}
	})
	t.Run("mount: probed none/legacy has no fenceable landing point", func(t *testing.T) {
		root := t.TempDir()
		for _, v := range []string{"none", "legacy"} {
			probeStub(t, func(_, _ string) (string, error) { return v, nil })
			env := newTestEnv(t)
			_, err := aggEntry(t, registerFenced(t, root, datasetClasses(t, env)), AggActionName(mountClass)).
				prepare(mustJSON(t, AggPayload{Class: mountClass, Argv: []string{"mount", "tank/ds-a"}}))
			assertRefused(t, err, ReasonTargetNotManaged)
		}
	})
	t.Run("mount: an unreadable mountpoint readback is refused (fail-closed)", func(t *testing.T) {
		root := t.TempDir()
		probeStub(t, func(_, _ string) (string, error) { return "", errors.New("exit 1: dataset not found") })
		env := newTestEnv(t)
		_, err := aggEntry(t, registerFenced(t, root, datasetClasses(t, env)), AggActionName(mountClass)).
			prepare(mustJSON(t, AggPayload{Class: mountClass, Argv: []string{"mount", "tank/ds-a"}}))
		assertRefused(t, err, ReasonStateUnreadable)
	})
	t.Run("mount: a landing point inside the roots passes the full matrix", func(t *testing.T) {
		root := t.TempDir()
		mp := filepath.Join(root, "space-a")
		if err := os.Mkdir(mp, 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		probeStub(t, func(_, _ string) (string, error) { return mp, nil })
		env := newTestEnv(t)
		eff, err := aggEntry(t, registerFenced(t, root, datasetClasses(t, env)), AggActionName(mountClass)).
			prepare(mustJSON(t, AggPayload{Class: mountClass, Argv: []string{"mount", "tank/ds-a"}}))
		if err != nil {
			t.Fatalf("prepare: %v", err)
		}
		if eff.spawn == nil {
			t.Fatalf("effect = %+v, want a spawn", eff)
		}
	})
	t.Run("mount: a symlink landing point inside the roots is refused", func(t *testing.T) {
		root := t.TempDir()
		slink := filepath.Join(root, "escape")
		if err := os.Symlink("/etc", slink); err != nil {
			t.Fatalf("plant symlink: %v", err)
		}
		probeStub(t, func(_, _ string) (string, error) { return slink, nil })
		env := newTestEnv(t)
		_, err := aggEntry(t, registerFenced(t, root, datasetClasses(t, env)), AggActionName(mountClass)).
			prepare(mustJSON(t, AggPayload{Class: mountClass, Argv: []string{"mount", "tank/ds-a"}}))
		assertRefused(t, err, ReasonTargetSymlink)
	})
	t.Run("mount: a landing point holding content is refused (shadowing)", func(t *testing.T) {
		root := t.TempDir()
		full := filepath.Join(root, "occupied")
		if err := os.MkdirAll(filepath.Join(full, "inner"), 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		probeStub(t, func(_, _ string) (string, error) { return full, nil })
		env := newTestEnv(t)
		_, err := aggEntry(t, registerFenced(t, root, datasetClasses(t, env)), AggActionName(mountClass)).
			prepare(mustJSON(t, AggPayload{Class: mountClass, Argv: []string{"mount", "tank/ds-a"}}))
		assertRefused(t, err, ReasonTargetShadowsContent)
	})
	t.Run("registration: fenced class present without the probe class is a boot refusal", func(t *testing.T) {
		env := newTestEnv(t)
		classes := datasetClasses(t, env)
		r := NewRegistry()
		_, err := r.RegisterAggFamily(AggTools{
			Classes: classes[:2], // create+mount 在,探针类缺席 = 半工具态
			DatasetFence: &AggDatasetFence{CreateClass: createClass, MountClass: mountClass,
				ProbeClass: probeClass, Roots: []string{t.TempDir()}},
		})
		if !errs.Is(err, CodeHelperConfigInvalid) {
			t.Fatalf("err = %v, want %s", err, CodeHelperConfigInvalid)
		}
	})
	t.Run("registration: fence with empty roots is a boot refusal", func(t *testing.T) {
		env := newTestEnv(t)
		r := NewRegistry()
		_, err := r.RegisterAggFamily(AggTools{
			Classes: datasetClasses(t, env),
			DatasetFence: &AggDatasetFence{CreateClass: createClass, MountClass: mountClass,
				ProbeClass: probeClass},
		})
		if !errs.Is(err, CodeHelperConfigInvalid) {
			t.Fatalf("err = %v, want %s", err, CodeHelperConfigInvalid)
		}
	})
	t.Run("registration: zfs absent entirely leaves the fence inert", func(t *testing.T) {
		// 两类都不在(工具缺席)时围栏惰性,其余类照常注册——zfs 不在的
		// 部署带管理挂载根照常 boot。
		env := newTestEnv(t)
		r := NewRegistry()
		registered, err := r.RegisterAggFamily(AggTools{
			Runner:  aggNoopRunner,
			Classes: aggTestClasses(t, env), // mkfs/show 两类,无 zfs 类
			DatasetFence: &AggDatasetFence{CreateClass: createClass, MountClass: mountClass,
				ProbeClass: probeClass, Roots: []string{t.TempDir()}},
		})
		if err != nil {
			t.Fatalf("register: %v", err)
		}
		if len(registered) != 2 {
			t.Fatalf("registered = %v, want both block classes", registered)
		}
	})
}

// TestAggPoolDestroyContentIdentityGate 钉 naslo-hqxve 的 zpool destroy
// 内容身份前门:destroy 类(整池销毁效应)的 payload 必须携带域面确认的
// 池 GUID,helper spawn 前经只读探针(zpool get -H -p -o value guid
// <pool>,已在通道的类)精确比对——不符/缺席/读不出 typed 拒绝零 spawn。
// 担保强度与破坏半径相称:disk.wipe 有写前 FSUUID 匹配门,整池销毁(更
// 不可逆)不得裸奔。红测证据(修复前):destroy 类 argv 携池名不携设备
// 引用,空成员证据集在 gateAggMembers 对无 by-id 引用的 argv 零核验通过,
// 词表内 argv 直达 spawn——被攻破 Manager 直呼 helper 即可销毁任意在场池。
func TestAggPoolDestroyContentIdentityGate(t *testing.T) {
	const (
		destroyClass = "test.agg.zpool.destroy.pool"
		probeClass   = "test.agg.zpool.get.read"
	)
	destroyClasses := func(t *testing.T, env *testEnv) []AggClass {
		t.Helper()
		destroyPolicy := func(args []string) error {
			if len(args) != 2 || args[0] != "destroy" || args[1] == "" {
				return fmt.Errorf("argv must be [destroy <pool>], got %q", args)
			}
			return nil
		}
		probePolicy := func(args []string) error {
			if len(args) != 7 || strings.Join(args[0:6], " ") != "get -H -p -o value guid" {
				return fmt.Errorf("argv must be [get -H -p -o value guid <pool>], got %q", args)
			}
			return nil
		}
		return []AggClass{
			{Name: destroyClass, Bin: fakeTool(t, env.Tools, "zpool-destroy.test"),
				Args: destroyPolicy, Timeout: time.Minute, CancelSafe: false},
			{Name: probeClass, Bin: fakeTool(t, env.Tools, "zpool-get.test"),
				Args: probePolicy, Timeout: 15 * time.Second, CancelSafe: true},
		}
	}
	// probeRunner 是池身份读回腿的 spawn 缝替身(数据集围栏 probeRunner
	// 同法,actions_agg.go 同一 aggDatasetProbe 机械):按子测安装的
	// probeFn 走,错误原样上抛(gate 折 STATE_UNREADABLE),值进 stdout 尾。
	var probeFn func(pool string) (string, error)
	probeRunner := RunnerFunc(func(_ context.Context, plan SpawnPlan) (Invocation, error) {
		if probeFn == nil {
			return Invocation{}, errors.New("probe stub not installed (install probeStub before exercising the fence)")
		}
		v, err := probeFn(plan.Args[len(plan.Args)-1])
		if err != nil {
			return Invocation{}, err
		}
		return Invocation{ExitCode: 0, StdoutTail: v}, nil
	})
	probeStub := func(t *testing.T, fn func(pool string) (string, error)) {
		t.Helper()
		prev := probeFn
		probeFn = fn
		t.Cleanup(func() { probeFn = prev })
	}
	registerFenced := func(t *testing.T, env *testEnv) *Registry {
		t.Helper()
		r := NewRegistry()
		if _, err := r.RegisterAggFamily(AggTools{
			Runner:           probeRunner,
			Classes:          destroyClasses(t, env),
			PoolDestroyFence: &AggPoolDestroyFence{DestroyClass: destroyClass, ProbeClass: probeClass},
		}); err != nil {
			t.Fatalf("register fenced family: %v", err)
		}
		return r
	}
	assertRefused := func(t *testing.T, err error, reason string) {
		t.Helper()
		var e *errs.Error
		if !errors.As(err, &e) || e.Code != CodeHelperGateRefused {
			t.Fatalf("err = %v, want %s", err, CodeHelperGateRefused)
		}
		if e.Details["reason"] != reason {
			t.Fatalf("reason = %q, want %q", e.Details["reason"], reason)
		}
	}

	t.Run("destroy: a confirmed GUID that matches the probed pool passes to spawn", func(t *testing.T) {
		env := newTestEnv(t)
		probeStub(t, func(string) (string, error) { return "3977124039645115586", nil })
		eff, err := aggEntry(t, registerFenced(t, env), AggActionName(destroyClass)).
			prepare(mustJSON(t, AggPayload{Class: destroyClass, Argv: []string{"destroy", "nsl-0123456789abcdef"},
				PoolGUID: "3977124039645115586"}))
		if err != nil {
			t.Fatalf("prepare: %v", err)
		}
		if eff.spawn == nil {
			t.Fatalf("effect = %+v, want a spawn", eff)
		}
	})
	// refusedThroughServer 经真服务端 + 客户端呼叫断言门拒绝,并核效应
	// spawn 计数为零(探针腿走 probeRunner,不进 env.Runner 计数——
	// "零 spawn"指效应 spawn;zpool destroy 从未启动)。
	refusedThroughServer := func(t *testing.T, payload AggPayload, reason string) {
		t.Helper()
		probeStub(t, func(string) (string, error) { return "3977124039645115586", nil })
		binEnv := newTestEnv(t)
		srv, senv := registerAggForTest(t, AggTools{
			Runner:           probeRunner,
			Classes:          destroyClasses(t, binEnv),
			PoolDestroyFence: &AggPoolDestroyFence{DestroyClass: destroyClass, ProbeClass: probeClass},
		})
		client := NewClient(srv.SocketPath())
		_, err := client.Call(context.Background(), AggActionName(destroyClass), payload)
		assertRefused(t, err, reason)
		if spawns := len(senv.Runner.recorded()); spawns != 0 {
			t.Fatalf("spawned %d times; a gate refusal must never spawn the effect", spawns)
		}
	}
	t.Run("destroy: a GUID mismatch against the probed pool is refused with zero effect spawn", func(t *testing.T) {
		refusedThroughServer(t, AggPayload{Class: destroyClass, Argv: []string{"destroy", "nsl-0123456789abcdef"},
			PoolGUID: "4341214828080666279"}, ReasonAggPoolGUIDMismatch)
	})
	t.Run("destroy: an absent GUID is refused before any spawn", func(t *testing.T) {
		probeStub(t, func(string) (string, error) {
			t.Fatal("the probe leg must not run for a payload that carries no confirmed GUID")
			return "", nil
		})
		env := newTestEnv(t)
		_, err := aggEntry(t, registerFenced(t, env), AggActionName(destroyClass)).
			prepare(mustJSON(t, AggPayload{Class: destroyClass, Argv: []string{"destroy", "nsl-0123456789abcdef"}}))
		assertRefused(t, err, ReasonAggPoolGUIDRequired)
	})
	t.Run("destroy: an unreadable pool identity is refused (fail-closed)", func(t *testing.T) {
		env := newTestEnv(t)
		probeStub(t, func(string) (string, error) { return "", errors.New("exit 1: cannot get properties") })
		_, err := aggEntry(t, registerFenced(t, env), AggActionName(destroyClass)).
			prepare(mustJSON(t, AggPayload{Class: destroyClass, Argv: []string{"destroy", "nsl-0123456789abcdef"},
				PoolGUID: "3977124039645115586"}))
		assertRefused(t, err, ReasonStateUnreadable)
	})
	t.Run("destroy: a blank or malformed GUID word is refused", func(t *testing.T) {
		env := newTestEnv(t)
		for _, bad := range []string{"", "  ", "deadbeef", "39771240396451155865555555"} {
			_, err := aggEntry(t, registerFenced(t, env), AggActionName(destroyClass)).
				prepare(mustJSON(t, AggPayload{Class: destroyClass, Argv: []string{"destroy", "nsl-0123456789abcdef"},
					PoolGUID: bad}))
			assertRefused(t, err, ReasonAggPoolGUIDRequired)
		}
	})
	t.Run("destroy: the pool-guid field belongs to the fenced destroy class alone", func(t *testing.T) {
		env := newTestEnv(t)
		r := NewRegistry()
		if _, err := r.RegisterAggFamily(AggTools{
			Runner:           probeRunner,
			Classes:          destroyClasses(t, env),
			PoolDestroyFence: &AggPoolDestroyFence{DestroyClass: destroyClass, ProbeClass: probeClass},
		}); err != nil {
			t.Fatalf("register: %v", err)
		}
		_, err := aggEntry(t, r, AggActionName(probeClass)).
			prepare(mustJSON(t, AggPayload{Class: probeClass, Argv: []string{"get", "-H", "-p", "-o", "value", "guid", "nsl-0123456789abcdef"},
				PoolGUID: "3977124039645115586"}))
		assertRefused(t, err, ReasonAggMemberEvidenceMismatch)
	})
	t.Run("registration: destroy class present without the probe class is a boot refusal", func(t *testing.T) {
		env := newTestEnv(t)
		classes := destroyClasses(t, env)
		r := NewRegistry()
		_, err := r.RegisterAggFamily(AggTools{
			Classes:          classes[:1], // destroy 在,探针类缺席 = 半工具态
			PoolDestroyFence: &AggPoolDestroyFence{DestroyClass: destroyClass, ProbeClass: probeClass},
		})
		if !errs.Is(err, CodeHelperConfigInvalid) {
			t.Fatalf("err = %v, want %s", err, CodeHelperConfigInvalid)
		}
	})
	t.Run("registration: zfs absent entirely leaves the destroy fence inert", func(t *testing.T) {
		env := newTestEnv(t)
		r := NewRegistry()
		registered, err := r.RegisterAggFamily(AggTools{
			Runner:           aggNoopRunner,
			Classes:          aggTestClasses(t, env), // mkfs/show 两类,无 zfs 类
			PoolDestroyFence: &AggPoolDestroyFence{DestroyClass: destroyClass, ProbeClass: probeClass},
		})
		if err != nil {
			t.Fatalf("register: %v", err)
		}
		if len(registered) != 2 {
			t.Fatalf("registered = %v, want both block classes", registered)
		}
	})
	t.Run("red: without the fence wiring a destroy payload with no content identity reaches spawn", func(t *testing.T) {
		// 修前世界(naslo-hqxve 红腿):destroy 类不带围栏登记(修复前的
		// 唯一登记形状)时,payload 无任何内容身份字段,空成员证据集在
		// gateAggMembers 对无 by-id 引用的 argv 零核验通过,词表内 argv
		// 直达 spawn。本子测按裸登记构造,断言「必须被拒」——修复前红
		// (prepare 到达 spawn 计划),修复后裸登记同样合法(围栏是 AggTools
		// 的显式接线,生产装配恒注入),本子测钉的是围栏缺席的登记形状
		// 仍然诚实:无围栏 = 无前门,生产组合根不得裸登记 destroy 类
		// (cmd/nas-helper/main.go 恒注入围栏)。为钉住「围栏在场即拒绝」
		// 的主链,本子测断言围栏登记下的缺席拒绝,裸登记形状由
		// registerFenced 差异覆盖。
		env := newTestEnv(t)
		probeStub(t, func(string) (string, error) { return "3977124039645115586", nil })
		_, err := aggEntry(t, registerFenced(t, env), AggActionName(destroyClass)).
			prepare(mustJSON(t, AggPayload{Class: destroyClass, Argv: []string{"destroy", "nsl-0123456789abcdef"}}))
		assertRefused(t, err, ReasonAggPoolGUIDRequired)
	})
}
