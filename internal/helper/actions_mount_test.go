package helper

// mount/umount 动作族回归：词形与封闭词表校验的负例表 + argv 渲染
// golden（复用旧仓 actions_zfs 的 argv 模板纪律：builder 只读 typed
// 字段，参数数组永不 shell）。

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"naslo/internal/errs"
)

func TestMountPayloadValidateClosedVocabulary(t *testing.T) {
	ok := MountPayload{Source: "/dev/disk/by-id/ata-disk", Target: "/srv/nas/leaf0", FSType: "ext4",
		Options: []string{"rw", "noatime", "nosuid"}}
	if err := ok.validate(); err != nil {
		t.Fatalf("valid payload refused: %v", err)
	}

	negative := []struct {
		name   string
		mutate func(*MountPayload)
		reason string
	}{
		{"relative source", func(p *MountPayload) { p.Source = "dev/sda" }, ReasonPathNotAbsolute},
		{"relative target", func(p *MountPayload) { p.Target = "srv/nas" }, ReasonPathNotAbsolute},
		{"empty source", func(p *MountPayload) { p.Source = "" }, ReasonPathNotAbsolute},
		{"NUL in source", func(p *MountPayload) { p.Source = "/dev/\x00disk" }, ReasonPathForbiddenChars},
		{"whitespace in target", func(p *MountPayload) { p.Target = "/srv/my nas" }, ReasonPathForbiddenChars},
		{"control char in source", func(p *MountPayload) { p.Source = "/dev/sda\n" }, ReasonPathForbiddenChars},
		{"fsType outside vocabulary", func(p *MountPayload) { p.FSType = "zfs" }, ReasonFSTypeUnknown},
		{"option outside vocabulary", func(p *MountPayload) { p.Options = []string{"ro", "nfsvers=4"} }, ReasonOptionUnknown},
		{"option with injection chars", func(p *MountPayload) { p.Options = []string{"rw,ro"} }, ReasonOptionUnknown},
		{"option with leading dash", func(p *MountPayload) { p.Options = []string{"-o"} }, ReasonOptionUnknown},
		{"empty option", func(p *MountPayload) { p.Options = []string{""} }, ReasonOptionUnknown},
	}
	for _, c := range negative {
		t.Run(c.name, func(t *testing.T) {
			p := ok
			c.mutate(&p)
			err := p.validate()
			var e *errs.Error
			if !errors.As(err, &e) || e.Code != CodeHelperGateRefused {
				t.Fatalf("err = %v, want %s", err, CodeHelperGateRefused)
			}
			if e.Details["reason"] != c.reason {
				t.Fatalf("reason = %q, want %q", e.Details["reason"], c.reason)
			}
		})
	}
}

func TestMountPayloadArgvGolden(t *testing.T) {
	t.Run("full form", func(t *testing.T) {
		p := MountPayload{Source: "/dev/disk/by-id/ata-x", Target: "/srv/nas/leaf0", FSType: "ext4",
			Options: []string{"rw", "noatime"}}
		want := []string{"-t", "ext4", "-o", "rw,noatime", "/dev/disk/by-id/ata-x", "/srv/nas/leaf0"}
		if got := p.argv(); fmt.Sprint(got) != fmt.Sprint(want) {
			t.Fatalf("argv = %v, want %v", got, want)
		}
	})
	t.Run("bare form", func(t *testing.T) {
		p := MountPayload{Source: "/dev/disk/by-id/ata-x", Target: "/srv/nas/leaf0"}
		want := []string{"/dev/disk/by-id/ata-x", "/srv/nas/leaf0"}
		if got := p.argv(); fmt.Sprint(got) != fmt.Sprint(want) {
			t.Fatalf("argv = %v, want %v", got, want)
		}
	})
}

func TestRegisterMountFamilyToolResolution(t *testing.T) {
	dir := t.TempDir()
	toolsDir := filepath.Join(dir, "tools")
	if err := os.MkdirAll(toolsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	mountBin := fakeTool(t, toolsDir, "mount")
	roots := []string{"/srv/spaces"}

	t.Run("relative tool path is a boot refusal", func(t *testing.T) {
		r := NewRegistry()
		if _, err := r.RegisterMountFamily(MountTools{MountTool: "mount", UmountTool: mountBin, ManagedRoots: roots}); err == nil {
			t.Fatalf("relative tool path accepted; PATH must never be consulted")
		}
		var e *errs.Error
		_, err := r.RegisterMountFamily(MountTools{MountTool: "mount", UmountTool: mountBin, ManagedRoots: roots})
		if !errors.As(err, &e) || e.Code != CodeHelperConfigInvalid {
			t.Fatalf("err = %v, want %s", err, CodeHelperConfigInvalid)
		}
	})

	t.Run("relative managed root is a boot refusal", func(t *testing.T) {
		r := NewRegistry()
		_, err := r.RegisterMountFamily(MountTools{MountTool: mountBin, UmountTool: mountBin, ManagedRoots: []string{"srv/rel"}})
		var e *errs.Error
		if !errors.As(err, &e) || e.Code != CodeHelperConfigInvalid {
			t.Fatalf("relative managed mount root must refuse the boot, got %v", err)
		}
	})

	t.Run("missing tool drops its action, the family rest registers", func(t *testing.T) {
		r := NewRegistry()
		registered, err := r.RegisterMountFamily(MountTools{
			MountTool:    filepath.Join(toolsDir, "absent-mount"),
			UmountTool:   fakeTool(t, toolsDir, "umount"),
			ManagedRoots: roots,
		})
		if err != nil {
			t.Fatalf("missing tool must drop the action, not refuse the boot: %v", err)
		}
		if fmt.Sprint(registered) != fmt.Sprint([]string{ActionUmount, ActionMountpointEnsure}) {
			t.Fatalf("registered = %v, want only %s", registered, ActionUmount)
		}
		if _, ok := r.lookup(ActionMount); ok {
			t.Fatalf("absent tool must leave %s unregistered", ActionMount)
		}
		if _, ok := r.lookup(ActionUmount); !ok {
			t.Fatalf("present tool must register %s", ActionUmount)
		}
	})

	t.Run("missing managed roots drop both mount.add and mount.remove (无围栏不开放)", func(t *testing.T) {
		// naslo-fb5q 诚实缺席 + 2026-11-03 审查轮收口:无围栏的 umount 可
		// 卸任意活动挂载点,无围栏的 mount.add 可挂任意宿主目录——两个面
		// 都根本不开放(agg 族 gateAggMountpoint 同一威胁模型同一裁决)。
		r := NewRegistry()
		registered, err := r.RegisterMountFamily(MountTools{
			MountTool:  mountBin,
			UmountTool: fakeTool(t, toolsDir, "umount"),
		})
		if err != nil {
			t.Fatalf("missing roots must drop the actions, not refuse the boot: %v", err)
		}
		if len(registered) != 0 {
			t.Fatalf("registered = %v, want nothing without managed roots", registered)
		}
		if _, ok := r.lookup(ActionMount); ok {
			t.Fatal("mount.add must stay unregistered without managed roots (无围栏不开放)")
		}
		if _, ok := r.lookup(ActionUmount); ok {
			t.Fatal("mount.remove must stay unregistered without managed roots")
		}
	})

	t.Run("non-executable file is not a tool", func(t *testing.T) {
		plain := filepath.Join(toolsDir, "plain")
		if err := os.WriteFile(plain, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		r := NewRegistry()
		registered, err := r.RegisterMountFamily(MountTools{MountTool: plain, UmountTool: mountBin, ManagedRoots: roots})
		if err != nil {
			t.Fatalf("non-executable tool must drop the action: %v", err)
		}
		if fmt.Sprint(registered) != fmt.Sprint([]string{ActionUmount, ActionMountpointEnsure}) {
			t.Fatalf("registered = %v, want only %s", registered, ActionUmount)
		}
	})
}

func TestUmountPayloadGates(t *testing.T) {
	// 词形门在 Validate，围栏与挂载判定在 Gate；经 registry 的 prepare 串联
	// 验证（naslo-fb5q：目标必须严格位于管理根内的活动挂载点）。
	dir := t.TempDir()
	toolsDir := filepath.Join(dir, "tools")
	if err := os.MkdirAll(toolsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	umountBin := fakeTool(t, toolsDir, "umount")
	r := NewRegistry()
	if _, err := r.RegisterMountFamily(MountTools{MountTool: umountBin, UmountTool: umountBin, ManagedRoots: []string{"/srv/spaces"}}); err != nil {
		t.Fatal(err)
	}
	entry, ok := r.lookup(ActionUmount)
	if !ok {
		t.Fatal("umount not registered")
	}
	if _, err := entry.prepare([]byte(`{"target":"srv/rel"}`)); err == nil {
		t.Fatalf("relative umount target accepted")
	}
	// 围栏负例：根外活动挂载点（系统挂载词形）与根内缺席挂载点分别拒绝。
	mustRefuse := func(payload string, wantReason string) {
		t.Helper()
		_, err := entry.prepare([]byte(payload))
		var e *errs.Error
		if !errors.As(err, &e) || e.Code != CodeHelperGateRefused {
			t.Fatalf("payload %s: err = %v, want %s", payload, err, CodeHelperGateRefused)
		}
		if e.Details["reason"] != wantReason {
			t.Fatalf("payload %s: reason = %q, want %q", payload, e.Details["reason"], wantReason)
		}
	}
	mustRefuse(`{"target":"/boot"}`, ReasonTargetNotManaged)
	mustRefuse(`{"target":"/srv/spaces/../etc"}`, ReasonTargetNotManaged)
	mustRefuse(`{"target":"/srv/spaces"}`, ReasonTargetNotManaged)
	mustRefuse(`{"target":"/srv/spaces/no-such-mount"}`, ReasonTargetNotMounted)
	active := "/srv/spaces/vault-01"
	prev := mountTable
	mountTable = func() ([]byte, error) {
		return []byte(fmt.Sprintf("1 0 254:0 / / rw - btrfs /dev/root rw\n2 1 254:1 / %s btrfs rw - btrfs /dev/root rw\n",
			mountinfoEscape(active))), nil
	}
	t.Cleanup(func() { mountTable = prev })
	eff, err := entry.prepare([]byte(fmt.Sprintf(`{"target":%q}`, active)))
	if err != nil {
		t.Fatalf("active managed mountpoint refused: %v", err)
	}
	if eff.spawn == nil || eff.spawn.Tool != umountBin || fmt.Sprint(eff.spawn.Args) != fmt.Sprint([]string{active}) {
		t.Fatalf("effect = %+v, want umount argv [%s]", eff.spawn, active)
	}
	if eff.spawn.Timeout != mountFamilyTimeout {
		t.Fatalf("timeout = %v, want the declared family timeout", eff.spawn.Timeout)
	}
}

// TestMountPayloadGrammarGuardsArgs：载荷无法把额外参数带进 argv——
// 词表/词形门之后，argv 只由 builder 从 typed 字段渲染（结构钉）。
func TestMountPayloadGrammarGuardsArgs(t *testing.T) {
	evil := MountPayload{Source: "/dev/disk/by-id/x", Target: "/srv/nas/x",
		Options: []string{"nosuid", "nodev"}}
	args := evil.argv()
	joined := strings.Join(args, " ")
	if strings.Contains(joined, "--") || strings.Contains(joined, ";") {
		t.Fatalf("argv contains option-injection: %v", args)
	}
}

// TestMountAddWiresPostEffectObservation：mount.add 的 effect 结构性携带
// 进程内读回腿（naslo-yp2s ②）——spawn 工具读回（probe）不用于本族，
// 读回 token 钉死在封闭词表内，防止后续重构静默掉观察面。
func TestMountAddWiresPostEffectObservation(t *testing.T) {
	dir := t.TempDir()
	mountBin := fakeTool(t, dir, "mount")
	r := NewRegistry()
	if _, err := r.RegisterMountFamily(MountTools{MountTool: mountBin, UmountTool: mountBin, ManagedRoots: []string{"/srv/spaces"}}); err != nil {
		t.Fatal(err)
	}
	entry, ok := r.lookup(ActionMount)
	if !ok {
		t.Fatal("mount.add not registered")
	}
	eff, err := entry.prepare([]byte(`{"source":"/dev/disk/by-id/ata-x","target":"/srv/spaces/vault-01"}`))
	if err != nil {
		t.Fatalf("prepare: %v", err)
	}
	if eff.observe == nil {
		t.Fatal("mount.add effect carries no post-effect observe leg (写后必观察 is not optional for this family)")
	}
	if eff.observe.UncertainReason != ReasonPostMountUnproven {
		t.Fatalf("observe reason = %q, want %s", eff.observe.UncertainReason, ReasonPostMountUnproven)
	}
	if eff.observe.Observe == nil {
		t.Fatal("observe leg declared without an Observe function")
	}
	if eff.probe != nil {
		t.Fatal("mount.add must not declare a spawn-tool probe (the two read-back legs are mutually exclusive)")
	}
	if err := eff.observe.Observe(); err == nil {
		// 目标缺席于真表：读回必须拒绝认账（把不认账折成 UNCERTAIN 是
		// execute 的职责；此处只钉 Observe 对不显示挂载的世界返回错误）。
		t.Fatal("observe over a world that does not show the mount must refuse to vouch")
	}
}

// mountAddEntry 装一套真服务端并取出 mount.add 的 registry 条目（计划/
// 执行拆分驱动用）：wire 呼叫的 prepare+execute 是原子的，门与效应之间
// 的文件系统置换只能在两段之间插手——身份分歧矩阵的驱动缝。
func mountAddEntry(t *testing.T) (*Server, *testEnv, actionEntry) {
	t.Helper()
	srv, env := newTestServer(t, nil)
	entry, ok := srv.cfg.Registry.lookup(ActionMount)
	if !ok {
		t.Fatal("mount.add not registered")
	}
	return srv, env, entry
}

// TestMountAddAnchorsGateTimeIdentity：mount.add 门期身份锚定的接线钉
// （naslo-yp2s）——真临时目录目标在 prepare 期锚定 (dev,ino)，未变世界
// 的读回凭锚定身份认账；同型替换后同一条读回腿不认账，证明锚定确实随
// Plan 流进了 observe 闭包（防重构把锚定静默掉）。
func TestMountAddAnchorsGateTimeIdentity(t *testing.T) {
	dir := t.TempDir()
	leaf := filepath.Join(dir, "leaf")
	if err := os.MkdirAll(leaf, 0o755); err != nil {
		t.Fatal(err)
	}
	mountBin := fakeTool(t, dir, "mount")
	r := NewRegistry()
	if _, err := r.RegisterMountFamily(MountTools{MountTool: mountBin, UmountTool: mountBin, ManagedRoots: []string{"/srv/spaces", dir}}); err != nil {
		t.Fatal(err)
	}
	entry, ok := r.lookup(ActionMount)
	if !ok {
		t.Fatal("mount.add not registered")
	}
	restoreTable(t, "") // 门相位：目标未挂载
	eff, err := entry.prepare([]byte(fmt.Sprintf(`{"source":"/dev/disk/by-id/ata-x","target":%q}`, leaf)))
	if err != nil {
		t.Fatalf("prepare: %v", err)
	}
	if eff.observe == nil || eff.observe.Observe == nil {
		t.Fatal("prepare must wire the observe leg with the gate-time anchor")
	}
	// 未变世界：表带着词形（外来设备号，排除设备对应腿的巧合）——凭
	// 锚定身份认账。
	foreign := siblingDeviceWordform(t, leaf)
	restoreTable(t, fmt.Sprintf("1 0 254:0 / / rw - btrfs /dev/root rw\n"+
		"2 1 %s / %s rw - ext4 /dev/sdb1 rw\n", foreign, mountinfoEscape(leaf)))
	if err := eff.observe.Observe(); err != nil {
		t.Fatalf("observe over the unchanged world must vouch through the anchored identity: %v", err)
	}
	// 同型替换叶子后，同一条读回腿不认账。
	if err := os.Remove(leaf); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(leaf, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := eff.observe.Observe(); err == nil {
		t.Fatal("a replaced leaf must not vouch: the gate-time anchor must flow into the observe leg")
	}
}

// TestMountAddPostEffectReadBack：mount.add 效应后读回腿的三态矩阵
// （naslo-yp2s）：mount(8) 以路径字符串重解析目标——本设计不阻止任何
// 落点（路径串 spawn 的固有极限），但一切可观察分歧（mountinfo 词形
// 缺席、目标链路出现符号链接、解析落点与表记录矛盾）折成
// INVOCATION_UNCERTAIN（先观察，绝不盲重试）。读回是进程内观察：不
// spawn 第二个子进程。真挂载不在测试面（非 root、无 VM）：表经假 seam
// 注入，身份经真临时目录（naslo-yp2s 的三重验证矩阵见
// TestMountAddIdentityDivergenceReadBack）。
func TestMountAddPostEffectReadBack(t *testing.T) {
	target := "/srv/spaces/vault-01" // 测试宿主上缺席：过遮蔽门（无遮蔽物）
	tableWithTarget := fmt.Sprintf("1 0 254:0 / / rw - btrfs /dev/root rw\n"+
		"2 1 254:1 / %s rw - ext4 /dev/sdb1 rw\n", mountinfoEscape(target))

	// freshCase 每个子测试一套新服务端/新 runner（计划数互不串扰）。
	freshCase := func(t *testing.T) (*Client, *testEnv) {
		t.Helper()
		srv, env := newTestServer(t, nil)
		return NewClient(srv.SocketPath()), env
	}

	t.Run("exit 0 with the target mounted settles OK and read-back spawns nothing", func(t *testing.T) {
		cl, env := freshCase(t)
		env.Runner.inv = Invocation{}
		restoreTable(t, tableWithTarget)
		if _, err := cl.Call(context.Background(), ActionMount, MountPayload{
			Source: "/dev/disk/by-id/ata-vault", Target: target,
		}); err != nil {
			t.Fatalf("call: %v", err)
		}
		if plans := env.Runner.recorded(); len(plans) != 1 {
			t.Fatalf("runner saw %d plans, want exactly the mount(8) spawn (read-back is in-process)", len(plans))
		}
	})

	t.Run("exit 0 but the mount landed elsewhere is UNCERTAIN POST_MOUNT_UNPROVEN", func(t *testing.T) {
		// 换靶形状：目录→符号链接替换后 mount(2) 跟随链接在别处落地，
		// 子进程照样退出 0——mountinfo 里没有目标词形，读回不认账。
		cl, env := freshCase(t)
		env.Runner.inv = Invocation{}
		restoreTable(t, "1 0 254:0 / / rw - btrfs /dev/root rw\n"+
			"2 1 254:1 / /etc rw - ext4 /dev/sdb1 rw\n")
		_, err := cl.Call(context.Background(), ActionMount, MountPayload{
			Source: "/dev/disk/by-id/ata-vault", Target: target,
		})
		if !errs.Is(err, CodeInvocationUncertain) {
			t.Fatalf("err = %v, want %s", err, CodeInvocationUncertain)
		}
		var e *errs.Error
		if !errors.As(err, &e) || e.Details["reason"] != ReasonPostMountUnproven {
			t.Fatalf("details = %+v, want reason %s", e, ReasonPostMountUnproven)
		}
		if plans := env.Runner.recorded(); len(plans) != 1 {
			t.Fatalf("runner saw %d plans, want exactly the mount(8) spawn (no probe child)", len(plans))
		}
	})

	t.Run("unreadable mount table after a successful exit is UNCERTAIN", func(t *testing.T) {
		cl, env := freshCase(t)
		env.Runner.inv = Invocation{}
		restoreTableError(t, errors.New("mountinfo vanished"))
		_, err := cl.Call(context.Background(), ActionMount, MountPayload{
			Source: "/dev/disk/by-id/ata-vault", Target: target,
		})
		if !errs.Is(err, CodeInvocationUncertain) {
			t.Fatalf("err = %v, want %s (effect happened, evidence unreadable)", err, CodeInvocationUncertain)
		}
	})

	t.Run("trailing-slash target matches the kernel's canonical mountinfo wordform", func(t *testing.T) {
		cl, env := freshCase(t)
		env.Runner.inv = Invocation{}
		restoreTable(t, tableWithTarget)
		if _, err := cl.Call(context.Background(), ActionMount, MountPayload{
			Source: "/dev/disk/by-id/ata-vault", Target: target + "/",
		}); err != nil {
			t.Fatalf("call: %v (read-back must compare Clean'd wordforms)", err)
		}
	})

	t.Run("a gate-absent target settles on the mountinfo string match alone", func(t *testing.T) {
		// 缺席目标的身份钉死需产品裁决（票面未裁，不动）：门放行、无锚定、
		// 效应后仅 mountinfo 词形核对即认账。目标钉死缺席，不依赖宿主形状。
		cl, env := freshCase(t)
		env.Runner.inv = Invocation{}
		absent := filepath.Join(env.Dir, "never-created")
		restoreTable(t, fmt.Sprintf("1 0 254:0 / / rw - btrfs /dev/root rw\n"+
			"2 1 254:1 / %s rw - ext4 /dev/sdb1 rw\n", mountinfoEscape(absent)))
		if _, err := cl.Call(context.Background(), ActionMount, MountPayload{
			Source: "/dev/disk/by-id/ata-vault", Target: absent,
		}); err != nil {
			t.Fatalf("call: %v (an absent target keeps the gate's pass; the string match vouches)", err)
		}
		if plans := env.Runner.recorded(); len(plans) != 1 {
			t.Fatalf("runner saw %d plans, want exactly the mount(8) spawn", len(plans))
		}
	})

	t.Run("observed mount(8) failure stays FAILED — the read-back never reclassifies it", func(t *testing.T) {
		cl, env := freshCase(t)
		env.Runner.inv = Invocation{ExitCode: 32, StderrTail: " mount: wrong fs type"}
		restoreTable(t, "1 0 254:0 / / rw - btrfs /dev/root rw\n") // 表里没有目标：若读回误跑，会折 UNCERTAIN
		_, err := cl.Call(context.Background(), ActionMount, MountPayload{
			Source: "/dev/disk/by-id/ata-vault", Target: target,
		})
		if !errs.Is(err, CodeInvocationFailed) {
			t.Fatalf("err = %v, want %s (read-back only follows an observed success)", err, CodeInvocationFailed)
		}
	})

	t.Run("gate refusal still spawns nothing, read-back never reached", func(t *testing.T) {
		cl, env := freshCase(t)
		holder := filepath.Join(env.Dir, "holder")
		if err := os.MkdirAll(holder, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(holder, "placeholder"), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		_, err := cl.Call(context.Background(), ActionMount, MountPayload{
			Source: "/dev/disk/by-id/ata-vault", Target: holder,
		})
		mustRefuseReason(t, err, ReasonTargetShadowsContent)
		if plans := env.Runner.recorded(); len(plans) != 0 {
			t.Fatalf("gate refusal must not spawn: %v", plans)
		}
	})
}

// TestMountAddIdentityDivergenceReadBack：mount.add 三重验证的身份分歧
// 矩阵（naslo-yp2s，全链经 prepare/execute 拆分驱动——门与效应之间的
// 置换无法穿过原子 wire 呼叫）。真挂载不在测试面：表经假 seam 注入，
// 身份经真临时目录钉死。
//
// 竞窗语义（诚实表述）：本设计不阻止 mount(2) 落别处或落在被替换的叶
// 目录（路径串 spawn 的固有极限），而是让可观察分歧永不认证。真挂载
// 覆盖词形路径后被覆盖目录的身份从词形不可达——「同型替换且挂载确落
// 在词形路径」在生产中不可证伪，读回按「走链落点与表记录相符」认账
// （TestVerifyMountedTargetDivergenceMatrix 的设备对应腿）；本矩阵里
// 同型替换判 UNCERTAIN 的前提是表记录与观察世界不一致（假表条目用外来
// 设备号钉死）。根治归 fd 锚定（票面①）。
func TestMountAddIdentityDivergenceReadBack(t *testing.T) {
	// twoPhase 装一套「门见未挂载、效应后见已挂载」的两相位假表，并做
	// 门期锚定（真临时目录目标，prepare 期走链钉身份）。假表条目带外来
	// 设备号（与承载临时目录的设备必不同）——表记录与观察世界不一致是
	// 本矩阵的钉死前提。返回的 leaf 在门与效应之间由各子测试置换。
	twoPhase := func(t *testing.T) (srv *Server, env *testEnv, eff effect, leaf, foreign string) {
		t.Helper()
		s, e, entry := mountAddEntry(t)
		srv, env = s, e
		leaf = filepath.Join(env.Dir, "leaf")
		if err := os.MkdirAll(leaf, 0o755); err != nil {
			t.Fatal(err)
		}
		foreign = siblingDeviceWordform(t, leaf)
		before := "1 0 254:0 / / rw - btrfs /dev/root rw\n"
		after := fmt.Sprintf("1 0 254:0 / / rw - btrfs /dev/root rw\n"+
			"2 1 %s / %s rw - ext4 /dev/sdb1 rw\n", foreign, mountinfoEscape(leaf))
		restoreTableAlternating(t, before, after)
		eff, err := entry.prepare([]byte(fmt.Sprintf(`{"source":"/dev/disk/by-id/ata-vault","target":%q}`, leaf)))
		if err != nil {
			t.Fatalf("prepare: %v", err)
		}
		if eff.observe == nil {
			t.Fatal("observe leg missing after prepare")
		}
		return srv, env, eff, leaf, foreign
	}

	t.Run("unchanged world with a gated identity settles OK", func(t *testing.T) {
		srv, env, eff, _, _ := twoPhase(t)
		env.Runner.inv = Invocation{}
		if _, err := srv.execute(eff); err != nil {
			t.Fatalf("execute: %v (the unchanged world must vouch through the gated identity)", err)
		}
		if plans := env.Runner.recorded(); len(plans) != 1 {
			t.Fatalf("runner saw %d plans, want exactly the mount(8) spawn (read-back is in-process)", len(plans))
		}
	})

	// pinWalkToAnchor 把走链缝钉在门期锚定的身份上：重验腿（经缝）永远
	// 见到门期世界——建模「换靶赢得重验→fork/exec 内联残余窗」的竞速胜
	// 利（naslo-yp2s 最小收口后的残余窗）；observe 腿走真路径（不经缝），
	// 检出残余窗内的换靶（UNCERTAIN）。效应后读回的残余值守面矩阵。
	pinWalkToAnchor := func(t *testing.T) {
		t.Helper()
		prev := mountIdentityWalk
		var anchored *mountTargetIdentity
		mountIdentityWalk = func(path string) (*mountTargetIdentity, error) {
			if anchored == nil {
				id, err := walkMountTargetIdentity(path)
				if err == nil {
					anchored = id
				}
				return id, err
			}
			copied := *anchored
			return &copied, nil
		}
		t.Cleanup(func() { mountIdentityWalk = prev })
	}

	t.Run("same-type replacement with an inconsistent record is UNCERTAIN", func(t *testing.T) {
		// 残余窗内的换靶：重验腿被钉在门期身份上（换靶赢得竞速窗），
		// mount(2) 落在词形路径，表记录（外来设备号）与效应后重走落点
		// （替身目录）矛盾——读回不认账（效应后读回的残余值守面）。
		pinWalkToAnchor(t)
		srv, env, eff, leaf, foreign := twoPhase(t)
		if err := os.Remove(leaf); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(leaf, 0o755); err != nil {
			t.Fatal(err)
		}
		env.Runner.inv = Invocation{}
		_, err := srv.execute(eff)
		if !errs.Is(err, CodeInvocationUncertain) {
			t.Fatalf("err = %v, want %s (the walk lands on a stranger, the record disagrees)", err, CodeInvocationUncertain)
		}
		var e *errs.Error
		if !errors.As(err, &e) || e.Details["reason"] != ReasonPostMountUnproven {
			t.Fatalf("details = %+v, want reason %s", e, ReasonPostMountUnproven)
		}
		_ = foreign
	})

	t.Run("symlink swap with the mount landed at the resolved location is UNCERTAIN", func(t *testing.T) {
		// 残余窗内的换靶形状：重验腿被钉在门期身份上，目录→符号链接替换
		// 赢得竞速窗后 mount(2) 跟随链接在解析落点着地，子进程照样退出 0
		// ——mountinfo 记录解析后词形，目标词形缺席，读回不认账。
		pinWalkToAnchor(t)
		srv, env, eff, leaf, _ := twoPhase(t)
		evil := filepath.Join(env.Dir, "evil")
		if err := os.MkdirAll(evil, 0o755); err != nil {
			t.Fatal(err)
		}
		restoreTable(t, fmt.Sprintf("1 0 254:0 / / rw - btrfs /dev/root rw\n"+
			"2 1 254:1 / %s rw - ext4 /dev/sdb1 rw\n", mountinfoEscape(evil)))
		if err := os.Remove(leaf); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(evil, leaf); err != nil {
			t.Fatal(err)
		}
		env.Runner.inv = Invocation{}
		_, err := srv.execute(eff)
		if !errs.Is(err, CodeInvocationUncertain) {
			t.Fatalf("err = %v, want %s (the wordform is absent from the table)", err, CodeInvocationUncertain)
		}
		var e *errs.Error
		if !errors.As(err, &e) || e.Details["reason"] != ReasonPostMountUnproven {
			t.Fatalf("details = %+v, want reason %s", e, ReasonPostMountUnproven)
		}
	})
}

// TestMountAddPreSpawnIdentityReverify 钉 naslo-yp2s 的效应前身份重验腿:
// 门期锚定的 (dev,ino) 在 spawn 启动前 no-follow 重走核对——门与效应之间
// 的目录→符号链接/同型目录换靶在效应前 typed 拒绝,零 spawn(遮蔽门放行
// 的世界必须仍是它放行时的世界;修复前换靶只在效应后被检出 UNCERTAIN,
// mount(8) 已经按换靶路径解析落盘)。残余窗如实钉注:重验与 mount(8) 的
// VFS 解析之间仍有一次内联竞窗,根治(fd 传给 mount(8))归票面①。
func TestMountAddPreSpawnIdentityReverify(t *testing.T) {
	// swapLeaf 用两目录 rename 舞步把 leaf 词形置换成替身目录:替身在门期
	// 已存在——两个目录并存,inode 恒不同,置换确定性成立(不赌删除重建的
	// inode 复用)。
	swapLeaf := func(t *testing.T, leaf, decoy string) {
		t.Helper()
		swapped := leaf + ".swapped-away"
		if err := os.Rename(leaf, swapped); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(decoy, leaf); err != nil {
			t.Fatal(err)
		}
	}
	prepare := func(t *testing.T, srv *Server, leaf string) effect {
		t.Helper()
		entry, ok := srv.cfg.Registry.lookup(ActionMount)
		if !ok {
			t.Fatal("mount.add not registered")
		}
		// 门相位的世界由各子测先行注入(空表/两相位表)——本助手不覆盖。
		eff, err := entry.prepare([]byte(fmt.Sprintf(`{"source":"/dev/disk/by-id/ata-vault","target":%q}`, leaf)))
		if err != nil {
			t.Fatalf("prepare: %v", err)
		}
		return eff
	}
	assertGateRefused := func(t *testing.T, err error, reason string) {
		t.Helper()
		var e *errs.Error
		if !errors.As(err, &e) || e.Code != CodeHelperGateRefused {
			t.Fatalf("err = %v, want %s (the pre-spawn reverify must refuse deterministically with zero effect, not fold a completed mount into UNCERTAIN)", err, CodeHelperGateRefused)
		}
		if reason != "" && e.Details["reason"] != reason {
			t.Fatalf("reason = %q, want %q", e.Details["reason"], reason)
		}
	}
	assertZeroSpawn := func(t *testing.T, env *testEnv) {
		t.Helper()
		if plans := env.Runner.recorded(); len(plans) != 0 {
			t.Fatalf("runner saw %d plans; a pre-spawn refusal must never spawn the effect", len(plans))
		}
	}

	t.Run("a same-type replacement between the gate and the effect is refused with zero spawn", func(t *testing.T) {
		srv, env := newTestServer(t, nil)
		leaf := filepath.Join(env.Dir, "leaf")
		decoy := filepath.Join(env.Dir, "decoy")
		for _, d := range []string{leaf, decoy} {
			if err := os.MkdirAll(d, 0o755); err != nil {
				t.Fatal(err)
			}
		}
		restoreTable(t, "") // 门相位:目标未挂载
		eff := prepare(t, srv, leaf)
		swapLeaf(t, leaf, decoy) // 门与效应之间的换靶
		_, err := srv.execute(eff)
		assertGateRefused(t, err, "MOUNT_TARGET_IDENTITY_DRIFT")
		assertZeroSpawn(t, env)
	})
	t.Run("a symlink replacement between the gate and the effect is refused with zero spawn", func(t *testing.T) {
		srv, env := newTestServer(t, nil)
		leaf := filepath.Join(env.Dir, "leaf")
		if err := os.MkdirAll(leaf, 0o755); err != nil {
			t.Fatal(err)
		}
		evil := filepath.Join(env.Dir, "evil")
		if err := os.MkdirAll(evil, 0o755); err != nil {
			t.Fatal(err)
		}
		restoreTable(t, "") // 门相位:目标未挂载
		eff := prepare(t, srv, leaf)
		if err := os.Remove(leaf); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(evil, leaf); err != nil {
			t.Fatal(err)
		}
		_, err := srv.execute(eff)
		assertGateRefused(t, err, ReasonPathSymlink)
		assertZeroSpawn(t, env)
	})
	t.Run("seam-driven: two walks returning different identities are refused with zero spawn", func(t *testing.T) {
		srv, env := newTestServer(t, nil)
		leaf := filepath.Join(env.Dir, "leaf")
		if err := os.MkdirAll(leaf, 0o755); err != nil {
			t.Fatal(err)
		}
		// 走链缝替身:第 1 次走链(Plan 期锚定)→身份 A,第 2 次(效应前
		// 重验)→身份 B——「门后换靶」由两次 stat 身份分歧驱动,不真 mount。
		calls := 0
		prev := mountIdentityWalk
		mountIdentityWalk = func(string) (*mountTargetIdentity, error) {
			calls++
			if calls == 1 {
				return &mountTargetIdentity{Dev: 254, Ino: 111}, nil
			}
			return &mountTargetIdentity{Dev: 254, Ino: 222}, nil
		}
		t.Cleanup(func() { mountIdentityWalk = prev })
		eff := prepare(t, srv, leaf)
		if calls != 1 {
			t.Fatalf("walk calls after prepare = %d, want 1 (the gate-time anchor)", calls)
		}
		_, err := srv.execute(eff)
		assertGateRefused(t, err, "MOUNT_TARGET_IDENTITY_DRIFT")
		assertZeroSpawn(t, env)
		if calls != 2 {
			t.Fatalf("walk calls after execute = %d, want 2 (the effect-time reverify)", calls)
		}
	})
	t.Run("an unchanged world still reaches the spawn", func(t *testing.T) {
		srv, env := newTestServer(t, nil)
		leaf := filepath.Join(env.Dir, "leaf")
		if err := os.MkdirAll(leaf, 0o755); err != nil {
			t.Fatal(err)
		}
		foreign := siblingDeviceWordform(t, leaf)
		restoreTableAlternating(t,
			"1 0 254:0 / / rw - btrfs /dev/root rw\n",
			fmt.Sprintf("1 0 254:0 / / rw - btrfs /dev/root rw\n"+
				"2 1 %s / %s rw - ext4 /dev/sdb1 rw\n", foreign, mountinfoEscape(leaf)))
		eff := prepare(t, srv, leaf)
		env.Runner.inv = Invocation{}
		if _, err := srv.execute(eff); err != nil {
			t.Fatalf("execute over the unchanged world: %v", err)
		}
		if plans := env.Runner.recorded(); len(plans) != 1 {
			t.Fatalf("runner saw %d plans, want exactly the mount(8) spawn", len(plans))
		}
	})
	t.Run("an absent target keeps the gate semantics (no anchor, no reverify refusal)", func(t *testing.T) {
		srv, env := newTestServer(t, nil)
		absent := filepath.Join(env.Dir, "absent") // 门放行缺席目标(现行为)
		restoreTable(t, "")                        // 门相位与读回相位:目标词形恒缺席
		eff := prepare(t, srv, absent)
		env.Runner.inv = Invocation{}
		_, err := srv.execute(eff) // 读回腿对空表不认账(UNCERTAIN)——与本腿无关
		if !errs.Is(err, CodeInvocationUncertain) {
			t.Fatalf("err = %v, want %s (the post-effect read-back owns the absent-target world)", err, CodeInvocationUncertain)
		}
		if plans := env.Runner.recorded(); len(plans) != 1 {
			t.Fatalf("runner saw %d plans, want the spawn (absent targets carry no identity to reverify)", len(plans))
		}
	})
}

// TestUmountWiresPostEffectObservation：mount.remove 的 effect 结构性携带
// 进程内读回腿（naslo-2h61k，与 mount.add 的接线钉对称）——防重构静默
// 掉观察面；读回 token 钉死在封闭词表内。
func TestUmountWiresPostEffectObservation(t *testing.T) {
	dir := t.TempDir()
	umountBin := fakeTool(t, dir, "umount")
	r := NewRegistry()
	if _, err := r.RegisterMountFamily(MountTools{MountTool: umountBin, UmountTool: umountBin, ManagedRoots: []string{"/srv/spaces"}}); err != nil {
		t.Fatal(err)
	}
	entry, ok := r.lookup(ActionUmount)
	if !ok {
		t.Fatal("mount.remove not registered")
	}
	target := "/srv/spaces/vault-01"
	mountedLine := fmt.Sprintf("1 0 254:0 / / rw - btrfs /dev/root rw\n"+
		"2 1 254:1 / %s rw - ext4 /dev/sdb1 rw\n", mountinfoEscape(target))
	restoreTable(t, mountedLine) // 门相位：目标是活动挂载点
	eff, err := entry.prepare([]byte(fmt.Sprintf(`{"target":%q}`, target)))
	if err != nil {
		t.Fatalf("prepare: %v", err)
	}
	if eff.observe == nil {
		t.Fatal("mount.remove effect carries no post-effect observe leg (写后必观察 is not optional for this family)")
	}
	if eff.observe.UncertainReason != ReasonPostUmountUnproven {
		t.Fatalf("observe reason = %q, want %s", eff.observe.UncertainReason, ReasonPostUmountUnproven)
	}
	if eff.observe.Observe == nil {
		t.Fatal("observe leg declared without an Observe function")
	}
	if eff.probe != nil {
		t.Fatal("mount.remove must not declare a spawn-tool probe (the two read-back legs are mutually exclusive)")
	}
	// 词形缺席 = 已证明缺席，读回认账；仍在表中 = 不认账。
	restoreTable(t, "1 0 254:0 / / rw - btrfs /dev/root rw\n")
	if err := eff.observe.Observe(); err != nil {
		t.Fatalf("proven absence must vouch: %v", err)
	}
	restoreTable(t, mountedLine)
	if err := eff.observe.Observe(); err == nil {
		t.Fatal("observe over a world that still records the mount must refuse to vouch")
	}
}

// TestUmountPostEffectReadBack：mount.remove 效应后读回腿的六态矩阵
// （naslo-2h61k）：umount(8) 退出 0 不是卸载证据——效应后按 mountinfo
// 核对目标词形确已缺席（已证明缺席是成功终态，与门的缺席拒绝分相位）；
// 仍挂载或表读不到折 INVOCATION_UNCERTAIN（先观察，绝不盲重试）；观察到
// 的 umount 失败终态不被读回重分类；门拒绝零 spawn。读回是进程内观察：
// 不 spawn 第二个子进程。
func TestUmountPostEffectReadBack(t *testing.T) {
	target := "/srv/spaces/vault-01"
	mountedLine := fmt.Sprintf("1 0 254:0 / / rw - btrfs /dev/root rw\n"+
		"2 1 254:1 / %s rw - ext4 /dev/sdb1 rw\n", mountinfoEscape(target))
	absentLine := "1 0 254:0 / / rw - btrfs /dev/root rw\n"

	freshCase := func(t *testing.T) (*Client, *testEnv) {
		t.Helper()
		srv, env := newTestServer(t, nil)
		return NewClient(srv.SocketPath()), env
	}

	t.Run("exit 0 with the target gone from the table settles OK", func(t *testing.T) {
		cl, env := freshCase(t)
		env.Runner.inv = Invocation{}
		restoreTableAlternating(t, mountedLine, absentLine)
		if _, err := cl.Call(context.Background(), ActionUmount, UmountPayload{Target: target}); err != nil {
			t.Fatalf("call: %v (proven absence is the unmount's success terminal)", err)
		}
		if plans := env.Runner.recorded(); len(plans) != 1 {
			t.Fatalf("runner saw %d plans, want exactly the umount(8) spawn (read-back is in-process)", len(plans))
		}
	})

	t.Run("exit 0 with the table still recording the mount is UNCERTAIN POST_UMOUNT_UNPROVEN", func(t *testing.T) {
		cl, env := freshCase(t)
		env.Runner.inv = Invocation{}
		restoreTableAlternating(t, mountedLine, mountedLine)
		_, err := cl.Call(context.Background(), ActionUmount, UmountPayload{Target: target})
		if !errs.Is(err, CodeInvocationUncertain) {
			t.Fatalf("err = %v, want %s (exit 0 conflicts with the kernel table)", err, CodeInvocationUncertain)
		}
		var e *errs.Error
		if !errors.As(err, &e) || e.Details["reason"] != ReasonPostUmountUnproven {
			t.Fatalf("details = %+v, want reason %s", e, ReasonPostUmountUnproven)
		}
		if plans := env.Runner.recorded(); len(plans) != 1 {
			t.Fatalf("runner saw %d plans, want exactly the umount(8) spawn (no probe child)", len(plans))
		}
	})

	t.Run("unreadable mount table after a successful exit is UNCERTAIN", func(t *testing.T) {
		cl, env := freshCase(t)
		env.Runner.inv = Invocation{}
		restoreTableThenError(t, mountedLine, errors.New("mountinfo vanished"))
		_, err := cl.Call(context.Background(), ActionUmount, UmountPayload{Target: target})
		if !errs.Is(err, CodeInvocationUncertain) {
			t.Fatalf("err = %v, want %s (effect happened, evidence unreadable)", err, CodeInvocationUncertain)
		}
	})

	t.Run("a non-canonical wordform is refused at the gate, never mis-read at the read-back", func(t *testing.T) {
		// 门按原词形判挂载（naslo-fb5q 既有姿势：非内核规范词形一律
		// fail-closed 拒绝，零效应）；读回才做 Clean 归一（单元矩阵
		// TestVerifyUnmountedTargetPhases 钉）——两个相位各按各的词形，
		// 非规范词形到不了读回。
		cl, env := freshCase(t)
		env.Runner.inv = Invocation{}
		restoreTable(t, mountedLine)
		mustRefuseReason(t, mustCall(t, cl, ActionUmount, UmountPayload{Target: target + "/"}), ReasonTargetNotMounted)
		if plans := env.Runner.recorded(); len(plans) != 0 {
			t.Fatalf("gate refusal must not spawn: %v", plans)
		}
	})

	t.Run("observed umount failure stays FAILED — the read-back never reclassifies it", func(t *testing.T) {
		cl, env := freshCase(t)
		env.Runner.inv = Invocation{ExitCode: 32, StderrTail: " umount: not mounted"}
		restoreTable(t, mountedLine) // 表里目标仍挂载：若读回误跑，会折 UNCERTAIN
		_, err := cl.Call(context.Background(), ActionUmount, UmountPayload{Target: target})
		if !errs.Is(err, CodeInvocationFailed) {
			t.Fatalf("err = %v, want %s (read-back only follows an observed success)", err, CodeInvocationFailed)
		}
	})

	t.Run("gate refusals spawn nothing, read-back never reached", func(t *testing.T) {
		cl, env := freshCase(t)
		env.Runner.inv = Invocation{}
		restoreTable(t, absentLine)
		mustRefuseReason(t, mustCall(t, cl, ActionUmount, UmountPayload{Target: "/boot"}), ReasonTargetNotManaged)
		mustRefuseReason(t, mustCall(t, cl, ActionUmount, UmountPayload{Target: target}), ReasonTargetNotMounted)
		if plans := env.Runner.recorded(); len(plans) != 0 {
			t.Fatalf("gate refusals must not spawn: %v", plans)
		}
	})
}

// mustCall 执行一次呼叫并返回其错误（负面矩阵的可读糖）。
func mustCall(t *testing.T, cl *Client, action string, payload any) error {
	t.Helper()
	_, err := cl.Call(context.Background(), action, payload)
	return err
}

// TestMountAddManagedRootFence 钉 mount.add 的管理根围栏(2026-11-03 审查
// 轮收口,与 agg 族 gateAggMountpoint/umount 围栏同一威胁模型):目标在
// 管理根外(系统目录词形、根本身、.. 穿越)一律 typed TARGET_NOT_MANAGED
// 零效应拒绝——被攻破的调用方不能令 root 把设备挂到管理树外的任意宿主
// 目录;根内词形放行(词形判定先行,防遮蔽探针归 gateMountTarget)。
func TestMountAddManagedRootFence(t *testing.T) {
	dir := t.TempDir()
	mountBin := fakeTool(t, dir, "mount")
	r := NewRegistry()
	if _, err := r.RegisterMountFamily(MountTools{MountTool: mountBin, UmountTool: mountBin, ManagedRoots: []string{"/srv/spaces"}}); err != nil {
		t.Fatal(err)
	}
	entry, ok := r.lookup(ActionMount)
	if !ok {
		t.Fatal("mount.add not registered")
	}
	restoreTable(t, "") // 门相位:目标未挂载
	mustRefuse := func(payload string) {
		t.Helper()
		_, err := entry.prepare([]byte(payload))
		var e *errs.Error
		if !errors.As(err, &e) || e.Code != CodeHelperGateRefused {
			t.Fatalf("payload %s: err = %v, want %s", payload, err, CodeHelperGateRefused)
		}
		if e.Details["reason"] != ReasonTargetNotManaged {
			t.Fatalf("payload %s: reason = %q, want %q", payload, e.Details["reason"], ReasonTargetNotManaged)
		}
	}
	mustRefuse(`{"source":"/dev/sdb1","target":"/etc"}`)
	mustRefuse(`{"source":"/dev/sdb1","target":"/mnt/host-share"}`)
	mustRefuse(`{"source":"/dev/sdb1","target":"/srv/spaces"}`)
	mustRefuse(`{"source":"/dev/sdb1","target":"/srv/spaces/../etc"}`)
	// 根内词形过围栏:缺席目标按门语义放行(gateMountTarget 对缺席目标
	// 不拒,锚定缺席保持门语义)——围栏只钉位置,真实目录不依赖宿主
	// /srv 可写。
	eff, err := entry.prepare([]byte(`{"source":"/dev/disk/by-id/ata-x","target":"/srv/spaces/vault-01"}`))
	if err != nil {
		t.Fatalf("in-root target refused: %v", err)
	}
	if eff.spawn == nil {
		t.Fatal("in-root target must reach the spawn effect")
	}
}
