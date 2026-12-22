package helper

// fstab 动作族验收(naslo-te0):受限根白名单 + 文件名门 + 前置摘要
// CAS + 备份先行 + 原子写 + 幂等。pre-spawn 全门在 prepare 内串联
// (Validate → Gates → Plan),任何拒绝发生在任何持久写之前。

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
)

// fstabFamilyEnv 装配一套 fstab 族测试环境:受限根目录 + 0644 fstab。
func fstabFamilyEnv(t *testing.T, content string) (*Registry, string) {
	t.Helper()
	root := t.TempDir()
	fstabPath := filepath.Join(root, "fstab")
	if err := os.WriteFile(fstabPath, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	r := NewRegistry()
	// mountRoots 钉住词法管理根(围栏是纯词形判定,无需真实存在);
	// fstabAddPayload 的挂载点 /srv/nas/data 在其内。
	registered, err := r.RegisterFstabFamily([]string{root}, []string{"/srv/nas"})
	if err != nil {
		t.Fatal(err)
	}
	if len(registered) != 2 {
		t.Fatalf("registered %v, want fstab.add+fstab.remove", registered)
	}
	return r, fstabPath
}

func mustFstabEntry(t *testing.T, r *Registry, action string, payload any) func() (effect, error) {
	t.Helper()
	entry, ok := r.lookup(action)
	if !ok {
		t.Fatalf("action %s not registered", action)
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	return func() (effect, error) { return entry.prepare(raw) }
}

func runFstabEffect(t *testing.T, eff effect) FstabResult {
	t.Helper()
	if eff.direct == nil {
		t.Fatal("fstab action must be a direct effect")
	}
	out, err := eff.direct(context.Background())
	if err != nil {
		t.Fatalf("direct effect: %v", err)
	}
	res, ok := out.(FstabResult)
	if !ok {
		t.Fatalf("result type %T, want FstabResult", out)
	}
	return res
}

func fstabAddPayload(path string) FstabAddPayload {
	return FstabAddPayload{
		Path:       path,
		Device:     "/dev/disk/by-id/ata-T5000_partitions_p1",
		MountPoint: "/srv/nas/data",
		FSType:     "ext4",
		Options:    []string{"noatime", "nosuid"},
		// ExpectedHash 由各测试填当前内容的摘要(乐观并发前置)。
	}
}

func TestFstabFamilyRegistrationPosture(t *testing.T) {
	t.Run("empty roots registers nothing", func(t *testing.T) {
		r := NewRegistry()
		registered, err := r.RegisterFstabFamily(nil, []string{"/srv/nas"})
		if err != nil || len(registered) != 0 {
			t.Fatalf("nil roots: registered=%v err=%v, want none", registered, err)
		}
		if _, ok := r.lookup(ActionFstabAdd); ok {
			t.Fatal("fstab.add must stay unregistered without roots (边界陈述)")
		}
	})
	t.Run("empty mount roots registers nothing (无围栏不开放)", func(t *testing.T) {
		r := NewRegistry()
		registered, err := r.RegisterFstabFamily([]string{t.TempDir()}, nil)
		if err != nil || len(registered) != 0 {
			t.Fatalf("nil mountRoots: registered=%v err=%v, want none", registered, err)
		}
		if _, ok := r.lookup(ActionFstabAdd); ok {
			t.Fatal("fstab.add must stay unregistered without mount roots (开机 root 挂载持久面的围栏)")
		}
	})
	t.Run("relative root is a boot refusal", func(t *testing.T) {
		r := NewRegistry()
		_, err := r.RegisterFstabFamily([]string{"etc"}, []string{"/srv/nas"})
		var e *errs.Error
		if !errors.As(err, &e) || e.Code != CodeHelperConfigInvalid {
			t.Fatalf("relative root err = %v, want %s", err, CodeHelperConfigInvalid)
		}
	})
	t.Run("Types() names the two actions", func(t *testing.T) {
		r, _ := fstabFamilyEnv(t, "")
		types := r.Types()
		joined := strings.Join(types, ",")
		if !strings.Contains(joined, ActionFstabAdd) || !strings.Contains(joined, ActionFstabRemove) {
			t.Fatalf("Types() = %v, want fstab.add and fstab.remove", types)
		}
	})
}

func TestFstabAddGates(t *testing.T) {
	content := "# header\nUUID=abc /boot vfat defaults 0 1\n"
	r, fstabPath := fstabFamilyEnv(t, content)
	good := fstabAddPayload(fstabPath)
	good.ExpectedHash = FstabHash(content)

	t.Run("stale expected hash is refused before any write", func(t *testing.T) {
		p := good
		p.ExpectedHash = FstabHash(content + "tampered\n")
		eff, err := mustFstabEntry(t, r, ActionFstabAdd, p)()
		var e *errs.Error
		if !errors.As(err, &e) || e.Code != CodeHelperGateRefused || e.Details["reason"] != ReasonFstabStale {
			t.Fatalf("stale hash: eff=%+v err=%v, want gate refusal %s", eff, err, ReasonFstabStale)
		}
		assertFstabUnchanged(t, fstabPath, content)
	})

	t.Run("malformed expected hash is refused", func(t *testing.T) {
		p := good
		p.ExpectedHash = "not-a-digest"
		_, err := mustFstabEntry(t, r, ActionFstabAdd, p)()
		if reasonOf(t, err) != ReasonFstabHashInvalid {
			t.Fatalf("bad digest: err = %v, want %s", err, ReasonFstabHashInvalid)
		}
	})

	t.Run("empty expected hash is refused (no blind writes)", func(t *testing.T) {
		p := good
		p.ExpectedHash = ""
		_, err := mustFstabEntry(t, r, ActionFstabAdd, p)()
		if reasonOf(t, err) != ReasonFstabHashInvalid {
			t.Fatalf("missing digest: err = %v, want %s", err, ReasonFstabHashInvalid)
		}
	})

	t.Run("target must be named fstab", func(t *testing.T) {
		p := good
		p.Path = filepath.Join(filepath.Dir(fstabPath), "fstab.bak")
		p.ExpectedHash = FstabHash("")
		_, err := mustFstabEntry(t, r, ActionFstabAdd, p)()
		if reasonOf(t, err) != ReasonFstabNameInvalid {
			t.Fatalf("non-fstab name: err = %v, want %s", err, ReasonFstabNameInvalid)
		}
	})

	t.Run("outside the allowed root is refused", func(t *testing.T) {
		p := good
		p.Path = "/etc/fstab"
		_, err := mustFstabEntry(t, r, ActionFstabAdd, p)()
		if reasonOf(t, err) != ReasonPathNotInAllowedRoot {
			t.Fatalf("outside root: err = %v, want %s", err, ReasonPathNotInAllowedRoot)
		}
	})

	t.Run("missing fstab fails closed (never treated as empty)", func(t *testing.T) {
		dir := t.TempDir()
		rr := NewRegistry()
		if _, err := rr.RegisterFstabFamily([]string{dir}, []string{"/srv/nas"}); err != nil {
			t.Fatal(err)
		}
		p := fstabAddPayload(filepath.Join(dir, "fstab"))
		p.ExpectedHash = FstabHash("")
		_, err := mustFstabEntry(t, rr, ActionFstabAdd, p)()
		if reasonOf(t, err) != ReasonFstabUnreadable {
			t.Fatalf("absent fstab: err = %v, want %s", err, ReasonFstabUnreadable)
		}
	})

	t.Run("oversized fstab is refused", func(t *testing.T) {
		rr, path := fstabFamilyEnv(t, strings.Repeat("#", maxWriteContentBytes+1))
		p := fstabAddPayload(path)
		p.ExpectedHash = FstabHash(strings.Repeat("#", maxWriteContentBytes+1))
		_, err := mustFstabEntry(t, rr, ActionFstabAdd, p)()
		if reasonOf(t, err) != ReasonFstabTooLarge {
			t.Fatalf("oversized: err = %v, want %s", err, ReasonFstabTooLarge)
		}
	})

	t.Run("symlink target is refused", func(t *testing.T) {
		dir := t.TempDir()
		target := filepath.Join(dir, "real")
		if err := os.WriteFile(target, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		link := filepath.Join(dir, "fstab")
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}
		rr := NewRegistry()
		if _, err := rr.RegisterFstabFamily([]string{dir}, []string{"/srv/nas"}); err != nil {
			t.Fatal(err)
		}
		p := fstabAddPayload(link)
		p.ExpectedHash = FstabHash(content)
		_, err := mustFstabEntry(t, rr, ActionFstabAdd, p)()
		if reasonOf(t, err) != ReasonPathSymlink {
			t.Fatalf("symlink: err = %v, want %s", err, ReasonPathSymlink)
		}
	})

	t.Run("group/world writable fstab is refused", func(t *testing.T) {
		rr, path := fstabFamilyEnv(t, content)
		if err := os.Chmod(path, 0o666); err != nil {
			t.Fatal(err)
		}
		p := fstabAddPayload(path)
		p.ExpectedHash = FstabHash(content)
		_, err := mustFstabEntry(t, rr, ActionFstabAdd, p)()
		if reasonOf(t, err) != ReasonModeUnsafe {
			t.Fatalf("world-writable: err = %v, want %s", err, ReasonModeUnsafe)
		}
		assertFstabUnchanged(t, path, content)
	})

	t.Run("zfs is refused by the shared blind-mount vocabulary", func(t *testing.T) {
		p := good
		p.FSType = "zfs"
		_, err := mustFstabEntry(t, r, ActionFstabAdd, p)()
		if reasonOf(t, err) != ReasonBlindMountForbidden {
			t.Fatalf("zfs: err = %v, want %s", err, ReasonBlindMountForbidden)
		}
	})

	t.Run("option injection is refused", func(t *testing.T) {
		p := good
		p.Options = []string{"defaults", "credentials=/root/.smb"}
		_, err := mustFstabEntry(t, r, ActionFstabAdd, p)()
		if reasonOf(t, err) != ReasonFstabOptionUnknown {
			t.Fatalf("credentials option: err = %v, want %s", err, ReasonFstabOptionUnknown)
		}
		assertFstabUnchanged(t, fstabPath, content)
	})
}

// TestFstabRootOverlapIsBootRefusal 钉住 naslo-d1a 项6 的注册期裁决:
// file.write 根是某 fstab 根的祖先(或相等)时,通用写面就能触到 fstab
// 本体与其 .naslo-*.bak 备份,绕过 fstab 族的摘要 CAS + 备份先行纪律——
// 这类交叠是启动配置错误,typed HELPER_CONFIG_INVALID 拒绝(boot 拒绝),
// 与相对根拒绝同码。两个注册顺序都拒绝(注册表记录两族根,与顺序无关)。
func TestFstabRootOverlapIsBootRefusal(t *testing.T) {
	assertConfigRefusal := func(t *testing.T, err error) {
		t.Helper()
		var e *errs.Error
		if !errors.As(err, &e) || e.Code != CodeHelperConfigInvalid {
			t.Fatalf("overlapping roots err = %v, want %s", err, CodeHelperConfigInvalid)
		}
	}
	t.Run("write root registered first, equal to the fstab root", func(t *testing.T) {
		r := NewRegistry()
		if _, err := r.RegisterFileWriteFamily([]string{"/etc"}); err != nil {
			t.Fatalf("file.write registration: %v", err)
		}
		_, err := r.RegisterFstabFamily([]string{"/etc"}, []string{"/srv/spaces"})
		assertConfigRefusal(t, err)
	})
	t.Run("fstab root registered first, write root is its ancestor", func(t *testing.T) {
		r := NewRegistry()
		if _, err := r.RegisterFstabFamily([]string{"/etc"}, []string{"/srv/spaces"}); err != nil {
			t.Fatalf("fstab registration: %v", err)
		}
		_, err := r.RegisterFileWriteFamily([]string{"/"})
		assertConfigRefusal(t, err)
	})
	// 反向不拒:fstab 本体与备份都落在 fstab 根直下,严格位于 fstab 根
	// 内部的写根触不到它们(谓词的精确边界,不是宽松全禁)。
	t.Run("write root strictly inside the fstab root registers", func(t *testing.T) {
		r := NewRegistry()
		if _, err := r.RegisterFstabFamily([]string{"/etc"}, []string{"/srv/spaces"}); err != nil {
			t.Fatalf("fstab registration: %v", err)
		}
		if _, err := r.RegisterFileWriteFamily([]string{"/etc/naslo-writes"}); err != nil {
			t.Fatalf("nested write root err = %v, want registration to succeed", err)
		}
	})
	// 同一形状、生产注册顺序(cmd/nas-helper:write 先于 fstab):写根先
	// 注册、fstab 根后注册且覆盖它——naslo-t55k 生产 flag 形状(fstab-root
	// /etc + write-root /etc/systemd/network)。与上一格同判:允许。这是
	// nas-a 实机 boot 拒绝(fstab root "/etc" covers the write root)的红。
	t.Run("fstab root registered second covers an existing write root (production flag shape)", func(t *testing.T) {
		r := NewRegistry()
		// 第二写根取 /var/lib/naslo-net-rollback 之外的中性路径:回退根
		// 不得作为 file.write 根(naslo-ktgq),fixture 不复活旧布局字面量。
		if _, err := r.RegisterFileWriteFamily([]string{"/etc/systemd/network", "/var/lib/naslo"}); err != nil {
			t.Fatalf("file.write registration: %v", err)
		}
		if _, err := r.RegisterFstabFamily([]string{"/etc"}, []string{"/srv/spaces"}); err != nil {
			t.Fatalf("fstab registration err = %v, want registration to succeed (fstab body and backups sit directly under the fstab root, outside the strictly nested write face)", err)
		}
	})
}

// TestFstabBackupRotationCapsAccumulation 钉住 naslo-d1a 项7 的保留策略:
// 每次实际改动都落一份 <path>.naslo-<ts>.bak,无上限即无限累积——改动后
// 目录里该目标的备份总数封顶 maxFstabBackups,最老的先淘汰,本次新备份
// 必在。预置 maxFstabBackups+1 份更老的备份(名字按 UTC 定宽时间戳,
// 字典序=时间序),加上本次共 cap+2 份 → 最老两份被淘汰。
func TestFstabBackupRotationCapsAccumulation(t *testing.T) {
	content := "/dev/sdb1 /srv/nas/extra btrfs defaults 0 0\nkeep me\n"
	r, fstabPath := fstabFamilyEnv(t, content)
	dir := filepath.Dir(fstabPath)
	var oldStamps []string
	for i := 0; i <= maxFstabBackups; i++ { // cap+1 份旧备份
		oldStamps = append(oldStamps, fmt.Sprintf("20240101T000000.%09dZ", i))
	}
	for _, ts := range oldStamps {
		old := filepath.Join(dir, filepath.Base(fstabPath)+".naslo-"+ts+".bak")
		if err := os.WriteFile(old, []byte("stale"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	p := fstabAddPayload(fstabPath)
	p.ExpectedHash = FstabHash(content)
	eff, err := mustFstabEntry(t, r, ActionFstabAdd, p)()
	if err != nil {
		t.Fatalf("prepare: %v", err)
	}
	res := runFstabEffect(t, eff)
	if !res.Changed || res.BackupPath == "" {
		t.Fatalf("result = %+v, want changed with a backup path", res)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var baks []string
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), filepath.Base(fstabPath)+".naslo-") && strings.HasSuffix(e.Name(), ".bak") {
			baks = append(baks, e.Name())
		}
	}
	if len(baks) != maxFstabBackups {
		t.Fatalf("backup files = %d (%v), want the cap %d", len(baks), baks, maxFstabBackups)
	}
	// 最老的两份被淘汰,本次新备份与最新旧份幸存。
	for _, stale := range oldStamps[:2] {
		name := filepath.Base(fstabPath) + ".naslo-" + stale + ".bak"
		for _, got := range baks {
			if got == name {
				t.Fatalf("oldest backup %q survived the rotation (kept: %v)", name, baks)
			}
		}
	}
	if _, err := os.Stat(res.BackupPath); err != nil {
		t.Fatalf("this edit's backup vanished: %v", err)
	}
	mid := filepath.Base(fstabPath) + ".naslo-" + oldStamps[maxFstabBackups] + ".bak"
	found := false
	for _, got := range baks {
		if got == mid {
			found = true
		}
	}
	if !found {
		t.Fatalf("newest pre-existing backup %q was pruned instead of the oldest (kept: %v)", mid, baks)
	}
}

func TestFstabAddWritesBackupThenContent(t *testing.T) {
	r, fstabPath := fstabFamilyEnv(t, fstabFixture)
	p := fstabAddPayload(fstabPath)
	p.ExpectedHash = FstabHash(fstabFixture)
	eff, err := mustFstabEntry(t, r, ActionFstabAdd, p)()
	if err != nil {
		t.Fatalf("prepare: %v", err)
	}
	res := runFstabEffect(t, eff)
	if !res.Changed || res.Path != fstabPath || res.BackupPath == "" {
		t.Fatalf("result = %+v, want changed with a backup path", res)
	}
	// 备份文件生成且内容是原始字节。
	saved, err := os.ReadFile(res.BackupPath)
	if err != nil {
		t.Fatalf("read backup: %v", err)
	}
	if string(saved) != fstabFixture {
		t.Fatal("backup does not carry the original bytes")
	}
	if fi, err := os.Stat(res.BackupPath); err != nil {
		t.Fatal(err)
	} else if fi.Mode().Perm() != 0o600 {
		t.Fatalf("backup mode %s, want 0600", fi.Mode().Perm())
	}
	if filepath.Dir(res.BackupPath) != filepath.Dir(fstabPath) {
		t.Fatal("backup must land next to the target")
	}
	// fstab 新内容:目标行被局部替换,未知行原样(同 fixture 测试),
	// 权限位沿用原文件(0644)。
	newContent, err := os.ReadFile(fstabPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(newContent), "/dev/disk/by-id/ata-T5000_partitions_p1 /srv/nas/data ext4 noatime,nosuid 0 0\n") {
		t.Fatalf("new content misses the edited target line:\n%s", newContent)
	}
	if !strings.Contains(string(newContent), "# a comment with trailing spaces   \n") {
		t.Fatal("comment line with trailing spaces lost")
	}
	if fi, err := os.Stat(fstabPath); err != nil {
		t.Fatal(err)
	} else if fi.Mode().Perm() != 0o644 {
		t.Fatalf("fstab mode %s, want the original 0644", fi.Mode().Perm())
	}
	// 幂等重放:基于新内容摘要再提交同一编辑 → changed=false,不落新备份。
	p.ExpectedHash = FstabHash(string(newContent))
	eff, err = mustFstabEntry(t, r, ActionFstabAdd, p)()
	if err != nil {
		t.Fatalf("replay prepare: %v", err)
	}
	res = runFstabEffect(t, eff)
	if res.Changed || res.BackupPath != "" {
		t.Fatalf("replay = %+v, want no-op without a backup", res)
	}
	bakCount := 0
	entries, err := os.ReadDir(filepath.Dir(fstabPath))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".bak") {
			bakCount++
		}
	}
	if bakCount != 1 {
		t.Fatalf("backup files = %d, want 1 (no-op must not mint one)", bakCount)
	}
}

func TestFstabRemoveWritesBackup(t *testing.T) {
	content := "/dev/sdb1 /srv/nas/extra btrfs defaults 0 0\nkeep me\n"
	r, fstabPath := fstabFamilyEnv(t, content)
	p := FstabRemovePayload{
		Path:         fstabPath,
		Device:       "/dev/sdb1",
		MountPoint:   "/srv/nas/extra",
		ExpectedHash: FstabHash(content),
	}
	eff, err := mustFstabEntry(t, r, ActionFstabRemove, p)()
	if err != nil {
		t.Fatalf("prepare: %v", err)
	}
	res := runFstabEffect(t, eff)
	if !res.Changed {
		t.Fatalf("remove reported no change: %+v", res)
	}
	got, err := os.ReadFile(fstabPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "keep me\n" {
		t.Fatalf("fstab after remove = %q", got)
	}
	saved, err := os.ReadFile(res.BackupPath)
	if err != nil || string(saved) != content {
		t.Fatalf("backup missing/changed: %q %v", saved, err)
	}
}

// TestFstabConcurrentSameHashCommitIsSerialized 钉住 naslo-jyr5:server
// 每连接独立 goroutine,跨连接动作并发无互斥;两条并发提交携带同一
// expectedHash、不同编辑,若摘要 CAS 只在观察期(Plan)核对,双双过门、
// 双双写盘,后写者静默覆盖前写者且双方收 Changed:true——fstab 条目
// 丢失。修复后效应期紧贴备份写入之前复核摘要+同族串行:恰一个
// Changed:true,另一个 typed FSTAB_STALE,幸存内容恰是赢家的编辑。
// 两个 effect 先全部 prepare(观察期都过,复刻丢失窗口),再并发跑。
func TestFstabConcurrentSameHashCommitIsSerialized(t *testing.T) {
	content := "UUID=one /srv/keep ext4 defaults 0 0\n"
	r, fstabPath := fstabFamilyEnv(t, content)
	pA := fstabAddPayload(fstabPath)
	pA.ExpectedHash = FstabHash(content)
	pB := fstabAddPayload(fstabPath)
	pB.Device = "/dev/disk/by-id/ata-OTHER_partitions_p1"
	pB.MountPoint = "/srv/nas/other"
	pB.ExpectedHash = FstabHash(content)
	effA, err := mustFstabEntry(t, r, ActionFstabAdd, pA)()
	if err != nil {
		t.Fatalf("prepare A: %v", err)
	}
	effB, err := mustFstabEntry(t, r, ActionFstabAdd, pB)()
	if err != nil {
		t.Fatalf("prepare B: %v", err)
	}

	type outcome struct {
		res     FstabResult
		err     error
		resType string // "changed" | "refused" | "other"
	}
	outcomes := make([]outcome, 2)
	var wg sync.WaitGroup
	wg.Add(2)
	for i, eff := range []effect{effA, effB} {
		go func(i int, eff effect) {
			defer wg.Done()
			res, err := eff.direct(context.Background())
			outcomes[i] = outcome{res: res.(FstabResult), err: err}
		}(i, eff)
	}
	wg.Wait()

	changedCount, staleCount := 0, 0
	winner := ""
	for i, oc := range outcomes {
		switch {
		case oc.err == nil && oc.res.Changed:
			changedCount++
			winner = []string{"A", "B"}[i]
		case oc.err != nil && reasonOf(t, oc.err) == ReasonFstabStale:
			staleCount++
		case oc.err != nil:
			t.Fatalf("outcome %d: err = %v, want changed or %s", i, oc.err, ReasonFstabStale)
		default:
			t.Fatalf("outcome %d: %+v with no error, want changed", i, oc.res)
		}
	}
	if changedCount != 1 || staleCount != 1 {
		t.Fatalf("outcomes = changed×%d stale×%d, want exactly one changed commit and one %s (silent lost update otherwise)", changedCount, staleCount, ReasonFstabStale)
	}
	// 幸存内容恰是赢家的编辑:赢家条目在,输家条目不在(没有被静默覆盖
	// 后双双报成功的世界)。
	got, err := os.ReadFile(fstabPath)
	if err != nil {
		t.Fatal(err)
	}
	wantLine := map[string]string{
		"A": "/dev/disk/by-id/ata-T5000_partitions_p1",
		"B": "/dev/disk/by-id/ata-OTHER_partitions_p1",
	}[winner]
	lostLine := map[string]string{
		"A": "/dev/disk/by-id/ata-OTHER_partitions_p1",
		"B": "/dev/disk/by-id/ata-T5000_partitions_p1",
	}[winner]
	if !strings.Contains(string(got), wantLine) {
		t.Fatalf("winner %s line missing from fstab:\n%s", winner, got)
	}
	if strings.Contains(string(got), lostLine) {
		t.Fatalf("loser line present alongside winner (both writes landed):\n%s", got)
	}
}

// TestFstabEffectRefusesParentSymlinkSwap 钉住 naslo-2q1x:落盘必须走
// fd 锚定的受控写(writeFileAtomicSecure,actions_filewrite.go 同款),
// 不是按路径解析目录组件的原子写(os.CreateTemp/os.Rename 那类)——
// gate(全链非符号链接的路径观察)到效应之间存在父目录被符号
// 链接整体替换的 TOCTOU 窗口,路径版会顺链把 fstab 本体与备份写进攻
// 击者目录还报成功。效应前注入替换;攻击者目录放逐字节同内容的
// fstab,摘要复核也过,隔离出「符号链接拒绝」这一条。
func TestFstabEffectRefusesParentSymlinkSwap(t *testing.T) {
	content := "UUID=one /srv/keep ext4 defaults 0 0\n"
	root := t.TempDir()
	sub := filepath.Join(root, "sub")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	fstabPath := filepath.Join(sub, "fstab")
	if err := os.WriteFile(fstabPath, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	r := NewRegistry()
	if _, err := r.RegisterFstabFamily([]string{root}, []string{"/srv/nas"}); err != nil {
		t.Fatal(err)
	}
	p := fstabAddPayload(fstabPath)
	p.ExpectedHash = FstabHash(content)
	eff, err := mustFstabEntry(t, r, ActionFstabAdd, p)()
	if err != nil {
		t.Fatalf("prepare (real directories must pass the gate): %v", err)
	}
	attacker := t.TempDir()
	if err := os.WriteFile(filepath.Join(attacker, "fstab"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(sub); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(attacker, sub); err != nil {
		t.Fatal(err)
	}
	_, err = eff.direct(context.Background())
	if reasonOf(t, err) != ReasonPathSymlink {
		t.Fatalf("parent symlink swap: err = %v, want reason %s", err, ReasonPathSymlink)
	}
	// 零落盘:攻击者目录不得出现任何新条目(本体/备份/临时残留)。
	entries, err := os.ReadDir(attacker)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	if len(names) != 1 || names[0] != "fstab" {
		t.Fatalf("the swapped-in directory received writes: %v", names)
	}
}

// assertFstabUnchanged 钉住"拒绝零落盘":文件字节必须保持原样。
func assertFstabUnchanged(t *testing.T, path, want string) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Fatalf("fstab was altered by a refused call:\n got %q\nwant %q", got, want)
	}
}

// reasonOf 取门拒绝的 reason token。
func reasonOf(t *testing.T, err error) string {
	t.Helper()
	var e *errs.Error
	if !errors.As(err, &e) {
		t.Fatalf("err = %v, want typed gate refusal", err)
	}
	return e.Details["reason"]
}

// 编译期钉:fstab 结果可被严格 JSON 解码(域侧按此形状解析回执)。
var _ = func() FstabResult {
	var res FstabResult
	if err := jsonx.DecodeStrict([]byte(`{"path":"/etc/fstab","changed":true}`), &res); err != nil {
		panic(err)
	}
	return res
}()

// TestFstabMountPointFence 钉 fstab 条目 mountPoint 的管理根围栏
// (2026-11-03 审查轮收口,与 mount.add 同一 posture):fstab 条目是开机
// root 挂载的持久化身,开机挂载无防遮蔽语义——根外 mountPoint(系统目录、
// 管理根本身、.. 穿越)对 fstab.add 与 fstab.remove 一律 typed
// TARGET_NOT_MANAGED 零落盘拒绝;根内词形放行。
func TestFstabMountPointFence(t *testing.T) {
	content := "UUID=one /srv/nas/keep ext4 defaults 0 0\n"
	r, fstabPath := fstabFamilyEnv(t, content)
	p := fstabAddPayload(fstabPath)
	p.ExpectedHash = FstabHash(content)
	outside := []string{"/etc", "/mnt/host-share", "/srv/nas", "/srv/nas/../etc", "/srv"}
	for _, mp := range outside {
		p.MountPoint = mp
		_, err := mustFstabEntry(t, r, ActionFstabAdd, p)()
		if reasonOf(t, err) != ReasonTargetNotManaged {
			t.Fatalf("mountPoint %s: reason = %v, want %s", mp, err, ReasonTargetNotManaged)
		}
	}
	// fstab.remove 同围栏:根外条目拒绝移除(对称:本族只管理根内挂载)。
	rm := FstabRemovePayload{
		Path: fstabPath, Device: "/dev/disk/by-id/ata-x",
		MountPoint: "/etc", ExpectedHash: FstabHash(content),
	}
	if _, err := mustFstabEntry(t, r, ActionFstabRemove, rm)(); reasonOf(t, err) != ReasonTargetNotManaged {
		t.Fatalf("remove outside: reason = %v, want %s", err, ReasonTargetNotManaged)
	}
	// 根内词形放行(改写一条在册行,changed=false 零落盘)。
	p.MountPoint = "/srv/nas/data"
	if _, err := mustFstabEntry(t, r, ActionFstabAdd, p)(); err != nil {
		t.Fatalf("in-root mountPoint refused: %v", err)
	}
	assertFstabUnchanged(t, fstabPath, content)
}
