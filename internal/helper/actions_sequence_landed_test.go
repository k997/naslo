package helper

// naslo-y1ndq 竖切钉测：用仓内既有假 configfs 树 + 假 Runner（nvmetcli /
// targetcli 的真二进制在生产机不可用，本测试钉的是序列机械的三态折叠，
// 不是 CLI 词形——词形由 providers 侧实机钉）验证四条「效应已落、收尾
// 不证」路径在 execute 里继续跑持久化腿，并把已落内核态如实写进快照。
//
// 假 Runner 扮演 nvmetcli save / targetcli saveconfig：它从假 configfs 树
// 读出当前内核态渲染成快照字节。断言因此是端到端的：执行后快照内容必须
// 反映已落变更（不含被撤 ACL / 被销毁 target），而不是停在旧字节。

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"naslo/internal/errs"
)

// stubConfigfsType 让 checkNvmetRoot/checkTargetcliRoot 把普通 tmpfs 假树
// 当作 configfs（生产即 syscall.Statfs）。
func stubConfigfsType(t *testing.T) {
	t.Helper()
	saved := statfsType
	statfsType = func(string) (int64, error) { return int64(configfsMagic), nil }
	t.Cleanup(func() { statfsType = saved })
}

// seedNvmetSubsystem 铺一棵最小 configfs 假树：一个 subsystem、它在 port 1
// 的链接、以及（可选）一条 allowed_hosts 链接与全局 host 对象。
func seedNvmetSubsystem(t *testing.T, root, nqn string, acls ...string) {
	t.Helper()
	for _, dir := range []string{
		filepath.Join(root, "subsystems", nqn, "namespaces"),
		filepath.Join(root, "subsystems", nqn, "allowed_hosts"),
		filepath.Join(root, "ports", "1", "subsystems"),
		filepath.Join(root, "hosts"),
	} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for attr, value := range map[string]string{
		"addr_trtype": "tcp", "addr_adrfam": "ipv4",
		"addr_traddr": "0.0.0.0", "addr_trsvcid": "4420",
	} {
		if err := os.WriteFile(filepath.Join(root, "ports", "1", attr), []byte(value), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(root, "subsystems", nqn),
		filepath.Join(root, "ports", "1", "subsystems", nqn)); err != nil {
		t.Fatal(err)
	}
	for _, host := range acls {
		hostPath := filepath.Join(root, "hosts", host)
		if err := os.MkdirAll(hostPath, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(hostPath, filepath.Join(root, "subsystems", nqn, "allowed_hosts", host)); err != nil {
			t.Fatal(err)
		}
	}
}

// stubRmdirLikeConfigfs 让假树上的 subsystem 移除按 configfs rmdir 语义
// 生效：namespaces/allowed_hosts 等 default group 随父目录一并回收。真实
// 内核里这一步由 configfs 完成，tmpfs 假树需要显式仿真。
func stubRmdirLikeConfigfs(t *testing.T, root, nqn string) {
	t.Helper()
	saved := removeNvmetSubsystemDir
	removeNvmetSubsystemDir = func(path string) error {
		return os.RemoveAll(path)
	}
	t.Cleanup(func() { removeNvmetSubsystemDir = saved })
}

// kernelSnapshotRunner 是 nvmetcli save / targetcli saveconfig 的替身：把
// plan 指向的持久化文件重写成「当前内核态」的渲染，模拟 CLI 从 configfs
// 生成快照的行为。render 决定快照内容。
func kernelSnapshotRunner(render func() (string, error)) RunnerFunc {
	return RunnerFunc(func(_ context.Context, plan SpawnPlan) (Invocation, error) {
		if len(plan.Args) != 2 || plan.Args[0] != "save" && plan.Args[0] != "saveconfig" {
			return Invocation{}, errors.New("unexpected persistence argv: " + strings.Join(plan.Args, " "))
		}
		content, err := render()
		if err != nil {
			return Invocation{}, err
		}
		// nvmetcli/targetcli 划过写文件；0600 模拟私有快照。
		return Invocation{ExitCode: 0}, os.WriteFile(plan.Args[1], []byte(content), 0o600)
	})
}

// nvmetKernelRender 渲染假 nvmet 内核态：子系统清单 + 每个子系统的 ACL 集。
func nvmetKernelRender(root string) func() (string, error) {
	return func() (string, error) {
		entries, err := os.ReadDir(filepath.Join(root, "subsystems"))
		if err != nil {
			return "", err
		}
		var names []string
		for _, e := range entries {
			names = append(names, e.Name())
		}
		sort.Strings(names)
		var b strings.Builder
		for _, nqn := range names {
			b.WriteString("subsystem " + nqn + "\n")
			acls, err := os.ReadDir(filepath.Join(root, "subsystems", nqn, "allowed_hosts"))
			if err != nil {
				return "", err
			}
			var hosts []string
			for _, a := range acls {
				hosts = append(hosts, a.Name())
			}
			sort.Strings(hosts)
			for _, host := range hosts {
				b.WriteString("  acl " + host + "\n")
			}
		}
		return b.String(), nil
	}
}

// TestNvmetLandedChangeRewritesSnapshotWhenClosingLegFails 竖切①：revoke 已摘
// 链接、读回已证缺席，但孤儿 host 清理失败（假树里 host 目录含残留文件，
// os.Remove 确定性 ENOTEMPTY）。断言：execute 折 UNCERTAIN，持久化腿仍跑，
// 快照内容不含被撤 ACL（重启不会复活授权）。
func TestNvmetLandedChangeRewritesSnapshotWhenClosingLegFails(t *testing.T) {
	stubConfigfsType(t)
	root := t.TempDir()
	const nqn = "nqn.2014-08.org.naslo.host:disk-1"
	const host = "nqn.2014-08.org.naslo.host:initiator-1"
	seedNvmetSubsystem(t, root, nqn, host)
	// 孤儿 host 清理失败：host 目录留一个文件，os.Remove 报 ENOTEMPTY。
	if err := os.WriteFile(filepath.Join(root, "hosts", host, "leftover"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	persistence := filepath.Join(root, "etc", "config.json")
	if err := os.MkdirAll(filepath.Dir(persistence), 0o700); err != nil {
		t.Fatal(err)
	}
	old := "stale snapshot with acl " + host + "\n"
	if err := os.WriteFile(persistence, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	var runs int
	base := kernelSnapshotRunner(nvmetKernelRender(root))
	runner := RunnerFunc(func(ctx context.Context, plan SpawnPlan) (Invocation, error) {
		runs++
		return base.Run(ctx, plan)
	})
	eff, err := nvmetMutation("/usr/sbin/nvmetcli", persistence,
		func() (NvmetTargetFacts, sequenceOutcome, error) {
			return revokeNvmetInitiator(root, "1", persistence, nqn, host)
		},
		func() (NvmetTargetFacts, error) { return observeNvmetTargetUnlocked(root, "1", nqn) },
		func(f NvmetTargetFacts) bool { return !factsHaveACL(f, host) })
	if err != nil {
		t.Fatal(err)
	}
	server := &Server{cfg: ServerConfig{Runner: runner}}
	if _, err := server.execute(eff); !errs.Is(err, CodeInvocationUncertain) {
		t.Fatalf("landed revoke with a failed orphan-host cleanup = %v, want INVOCATION_UNCERTAIN", err)
	}
	if runs != 1 {
		t.Fatalf("persistence ran %d times; the landed change must still rewrite the snapshot (want 1)", runs)
	}
	got, err := os.ReadFile(persistence)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(got), host) {
		t.Fatalf("snapshot still serializes the revoked ACL %q:\n%s", host, got)
	}
	if string(got) == old {
		t.Fatal("snapshot was not rewritten after the landed revoke")
	}
}

// TestNvmetDestroyLandedRewritesSnapshotWhenPortReclaimFails 竖切②：destroy
// 已摘链接与 subsystem，但 port 回收失败（假树 port 目录非空，os.Remove
// 确定性 ENOTEMPTY）。断言：UNCERTAIN + 快照已重写且不含已销毁 subsystem。
func TestNvmetDestroyLandedRewritesSnapshotWhenPortReclaimFails(t *testing.T) {
	stubConfigfsType(t)
	root := t.TempDir()
	const nqn = "nqn.2014-08.org.naslo.host:disk-2"
	seedNvmetSubsystem(t, root, nqn) // 无 ACL，destroy 前置门通过
	// configfs rmdir 语义仿真：subsystem 的 default group 子目录随父目录
	// 一并回收（真实内核行为；tmpfs 假树需手动模拟）。port 目录回收失败
	// 由 port 树里的残余文件确定性制造（os.Remove 对非空目录 ENOTEMPTY）。
	stubRmdirLikeConfigfs(t, root, nqn)
	if err := os.WriteFile(filepath.Join(root, "ports", "1", "residual"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	persistence := filepath.Join(root, "etc", "config.json")
	if err := os.MkdirAll(filepath.Dir(persistence), 0o700); err != nil {
		t.Fatal(err)
	}
	old := "subsystem " + nqn + "\n"
	if err := os.WriteFile(persistence, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	var runs int
	base := kernelSnapshotRunner(nvmetKernelRender(root))
	runner := RunnerFunc(func(ctx context.Context, plan SpawnPlan) (Invocation, error) {
		runs++
		return base.Run(ctx, plan)
	})
	eff, err := nvmetMutation("/usr/sbin/nvmetcli", persistence,
		func() (NvmetTargetFacts, sequenceOutcome, error) {
			return destroyNvmetTarget(root, "1", "ipv4", "0.0.0.0", persistence, nqn)
		},
		func() (NvmetTargetFacts, error) { return observeNvmetTargetUnlocked(root, "1", nqn) },
		func(f NvmetTargetFacts) bool { return !f.Present })
	if err != nil {
		t.Fatal(err)
	}
	server := &Server{cfg: ServerConfig{Runner: runner}}
	if _, err := server.execute(eff); !errs.Is(err, CodeInvocationUncertain) {
		t.Fatalf("landed destroy with a failed port reclaim = %v, want INVOCATION_UNCERTAIN", err)
	}
	if runs != 1 {
		t.Fatalf("persistence ran %d times; the landed destroy must still rewrite the snapshot (want 1)", runs)
	}
	got, err := os.ReadFile(persistence)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(got), nqn) {
		t.Fatalf("snapshot still serializes the destroyed subsystem %q:\n%s", nqn, got)
	}
}

// TestNvmetRevokeOfAbsentACLConverges 竖切③：ACL 已缺席而记录仍 granted ——
// revoke 走收敛路径（成功），持久化腿跑过一次且允许快照字节不变（内核与
// 请求态一致，没有新事实可记）。旧读法在这里 NOT_FOUND，记录永远 granted。
func TestNvmetRevokeOfAbsentACLConverges(t *testing.T) {
	stubConfigfsType(t)
	root := t.TempDir()
	const nqn = "nqn.2014-08.org.naslo.host:disk-3"
	const host = "nqn.2014-08.org.naslo.host:initiator-3"
	seedNvmetSubsystem(t, root, nqn) // ACL 缺席
	persistence := filepath.Join(root, "etc", "config.json")
	if err := os.MkdirAll(filepath.Dir(persistence), 0o700); err != nil {
		t.Fatal(err)
	}
	stable := "subsystem " + nqn + "\n"
	if err := os.WriteFile(persistence, []byte(stable), 0o600); err != nil {
		t.Fatal(err)
	}
	var runs int
	base := kernelSnapshotRunner(nvmetKernelRender(root))
	runner := RunnerFunc(func(ctx context.Context, plan SpawnPlan) (Invocation, error) {
		runs++
		return base.Run(ctx, plan)
	})
	eff, err := nvmetMutation("/usr/sbin/nvmetcli", persistence,
		func() (NvmetTargetFacts, sequenceOutcome, error) {
			return revokeNvmetInitiator(root, "1", persistence, nqn, host)
		},
		func() (NvmetTargetFacts, error) { return observeNvmetTargetUnlocked(root, "1", nqn) },
		func(f NvmetTargetFacts) bool { return !factsHaveACL(f, host) })
	if err != nil {
		t.Fatal(err)
	}
	server := &Server{cfg: ServerConfig{Runner: runner}}
	result, err := server.execute(eff)
	if err != nil {
		t.Fatalf("convergent revoke of an absent ACL = %v, want success", err)
	}
	facts, ok := result.(NvmetTargetFacts)
	if !ok || factsHaveACL(facts, host) {
		t.Fatalf("convergent revoke result = %#v, want the ACL absent", result)
	}
	if runs != 1 {
		t.Fatalf("persistence ran %d times; a convergent revoke must still rewrite the snapshot anchor (want 1)", runs)
	}
	got, err := os.ReadFile(persistence)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != stable {
		t.Fatalf("convergent revoke changed the snapshot bytes: %q, want %q", got, stable)
	}
}

// TestTargetcliLandedUnmapRewritesSnapshotWhenBackstoreRetireFails 竖切④：
// unmap 已摘 LUN 映射，但 backstore 回收失败（假树对象目录非空，os.Remove
// 确定性 ENOTEMPTY）。断言：UNCERTAIN + 快照已重写且不含该 LUN/backing。
func TestTargetcliLandedUnmapRewritesSnapshotWhenBackstoreRetireFails(t *testing.T) {
	stubConfigfsType(t)
	root := t.TempDir()
	iqn := "iqn.2026-01.org.naslo.test:disk"
	bsDir := seedTargetcliBackstore(t, root, "iblock", 0, "naslo-vol-test", "/dev/naslo-test")
	seedTargetcliTarget(t, root, iqn, bsDir)
	persistence := filepath.Join(root, "etc", "saveconfig.json")
	if err := os.MkdirAll(filepath.Dir(persistence), 0o700); err != nil {
		t.Fatal(err)
	}
	old := "target " + iqn + " lun_0\n"
	if err := os.WriteFile(persistence, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	render := func() (string, error) {
		lunRoot := filepath.Join(root, "iscsi", iqn, targetcliTPG, "lun")
		entries, err := os.ReadDir(lunRoot)
		if err != nil {
			return "", err
		}
		var b strings.Builder
		b.WriteString("target " + iqn + "\n")
		for _, e := range entries {
			b.WriteString("  " + e.Name() + "\n")
		}
		return b.String(), nil
	}
	var runs int
	base := kernelSnapshotRunner(render)
	runner := RunnerFunc(func(ctx context.Context, plan SpawnPlan) (Invocation, error) {
		runs++
		return base.Run(ctx, plan)
	})
	eff, err := targetcliMutation("/usr/bin/targetcli", persistence,
		func() (TargetcliTargetFacts, sequenceOutcome, error) {
			return unmapTargetcliLun(root, persistence, iqn, 0)
		},
		func() (TargetcliTargetFacts, error) { return observeTargetcliTargetUnlocked(root, iqn) },
		func(f TargetcliTargetFacts) bool { return !targetcliFactsHaveLUNID(f, 0) })
	if err != nil {
		t.Fatal(err)
	}
	server := &Server{cfg: ServerConfig{Runner: runner}}
	if _, err := server.execute(eff); !errs.Is(err, CodeInvocationUncertain) {
		t.Fatalf("landed unmap with a failed backstore retirement = %v, want INVOCATION_UNCERTAIN", err)
	}
	if runs != 1 {
		t.Fatalf("persistence ran %d times; the landed unmap must still rewrite the snapshot (want 1)", runs)
	}
	got, err := os.ReadFile(persistence)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(got), "lun_0") {
		t.Fatalf("snapshot still serializes the unmapped LUN:\n%s", got)
	}
	if string(got) == old {
		t.Fatal("snapshot was not rewritten after the landed unmap")
	}
}

// TestTargetcliRevokeOfAbsentACLConverges：targetcli 侧 ACL 缺席的收敛路径
// （与 nvmet 同款）——成功 + 持久化腿跑一次。
func TestTargetcliRevokeOfAbsentACLConverges(t *testing.T) {
	stubConfigfsType(t)
	root := t.TempDir()
	iqn := "iqn.2026-01.org.naslo.test:disk2"
	bsDir := seedTargetcliBackstore(t, root, "iblock", 0, "naslo-vol-test", "/dev/naslo-test")
	seedTargetcliTarget(t, root, iqn, bsDir)
	persistence := filepath.Join(root, "etc", "saveconfig.json")
	if err := os.MkdirAll(filepath.Dir(persistence), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(persistence, []byte("snapshot\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var runs int
	runner := RunnerFunc(func(context.Context, SpawnPlan) (Invocation, error) {
		runs++
		return Invocation{ExitCode: 0}, nil
	})
	const absent = "iqn.1998-10.org.naslo.test:never-granted"
	eff, err := targetcliMutation("/usr/bin/targetcli", persistence,
		func() (TargetcliTargetFacts, sequenceOutcome, error) {
			return revokeTargetcliInitiator(root, persistence, iqn, absent)
		},
		func() (TargetcliTargetFacts, error) { return observeTargetcliTargetUnlocked(root, iqn) },
		func(f TargetcliTargetFacts) bool { return !targetcliFactsHaveACL(f, absent) })
	if err != nil {
		t.Fatal(err)
	}
	server := &Server{cfg: ServerConfig{Runner: runner}}
	result, err := server.execute(eff)
	if err != nil {
		t.Fatalf("convergent targetcli revoke of an absent ACL = %v, want success", err)
	}
	facts, ok := result.(TargetcliTargetFacts)
	if !ok || targetcliFactsHaveACL(facts, absent) {
		t.Fatalf("convergent revoke result = %#v, want the ACL absent", result)
	}
	if runs != 1 {
		t.Fatalf("persistence ran %d times; a convergent revoke must still rewrite the snapshot anchor (want 1)", runs)
	}
}

// TestNvmetGrantSuccessStillRequiresSnapshotMovement 钉住收敛开关不得被滥用：
// 普通授予（内核从无 ACL 变成有 ACL）必须证明快照字节发生了变化——Converged
// 只属于「内核早已是目标态」的收敛路径。
func TestNvmetGrantSuccessStillRequiresSnapshotMovement(t *testing.T) {
	stubConfigfsType(t)
	root := t.TempDir()
	const nqn = "nqn.2014-08.org.naslo.host:disk-4"
	const host = "nqn.2014-08.org.naslo.host:initiator-4"
	seedNvmetSubsystem(t, root, nqn)
	persistence := filepath.Join(root, "etc", "config.json")
	if err := os.MkdirAll(filepath.Dir(persistence), 0o700); err != nil {
		t.Fatal(err)
	}
	old := "subsystem " + nqn + "\n"
	if err := os.WriteFile(persistence, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	// 假 Runner 什么都不写：快照停在旧字节。普通授予必须因此判 UNCERTAIN
	// （无法证明持久化生效），不得借收敛开关放行。
	runner := RunnerFunc(func(context.Context, SpawnPlan) (Invocation, error) {
		return Invocation{ExitCode: 0}, nil
	})
	eff, err := nvmetMutation("/usr/sbin/nvmetcli", persistence,
		func() (NvmetTargetFacts, sequenceOutcome, error) {
			return grantNvmetInitiator(root, "1", persistence, nqn, host)
		},
		func() (NvmetTargetFacts, error) { return observeNvmetTargetUnlocked(root, "1", nqn) },
		func(f NvmetTargetFacts) bool { return factsHaveACL(f, host) })
	if err != nil {
		t.Fatal(err)
	}
	server := &Server{cfg: ServerConfig{Runner: runner}}
	if _, err := server.execute(eff); !errs.Is(err, CodeInvocationUncertain) {
		t.Fatalf("grant with an unchanged snapshot = %v, want INVOCATION_UNCERTAIN (the snapshot must move for a real mutation)", err)
	}
}
