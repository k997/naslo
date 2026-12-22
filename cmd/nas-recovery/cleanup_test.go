package main

// cleanup_test.go — `nas-recovery cleanup` 子命令的出口配对钉测(NX-0427
// 同一纪律):dry-run = rc0 + 逐项列表 + 零写入;-confirm = 执行 + 写后
// 观察;未知 flag = rc!=0 + stderr。ownership 判定本身由域面钉测负责,
// 这里钉 CLI 出口与"盘点不写、确认才写"的边界。

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"naslo/internal/domain/recovery"
	"naslo/internal/testutil"
)

// cleanupCLIFixture 是 CLI 测试现场:真管理控制库(真迁移链;
// mount_records 台账所在,两进程拓扑 §1.1)+ 台账行 + fstab(NAS 条目 +
// 外部条目)+ 一份 NAS 命名备份。
func cleanupCLIFixture(t *testing.T) (dataDir, fstab string) {
	t.Helper()
	dataDir = t.TempDir()
	db := testutil.OpenControlCloneAt(t, filepath.Join(dataDir, recovery.ManagerDBFileName))
	ctx := context.Background()
	stamp := "2026-10-06T00:00:00.000000000Z"
	for _, row := range [][]any{
		{"mnt-cli-1", "/dev/disk/by-id/ata-cli", "/srv/naslo/space1", "APPLIED"},
		{"mnt-cli-2", "/dev/disk/by-id/ata-pend", "/srv/naslo/pend", "PENDING"},
	} {
		if err := db.Mutate(ctx, func(tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx,
				`INSERT INTO mount_records (id, space_id, device, mount_point, fs_type, options, state, backup_path, created_at, updated_at)
				 VALUES (?, '', ?, ?, 'ext4', 'defaults', ?, '', ?, ?)`,
				row[0], row[1], row[2], row[3], stamp, stamp)
			return err
		}); err != nil {
			t.Fatalf("seed claim %v: %v", row[0], err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close seeded db: %v", err)
	}
	fstab = filepath.Join(dataDir, "fstab")
	content := "# head\n" +
		"/dev/sda1 / ext4 noatime 0 1\n" +
		"/dev/disk/by-id/ata-cli /srv/naslo/space1 ext4 defaults,nofail 0 0\n"
	if err := os.WriteFile(fstab, []byte(content), 0o644); err != nil {
		t.Fatalf("write fstab: %v", err)
	}
	backup := fstab + ".naslo-20260101T000000000000000Z.bak"
	if err := os.WriteFile(backup, []byte("pre-edit\n"), 0o600); err != nil {
		t.Fatalf("write backup: %v", err)
	}
	return dataDir, fstab
}

func digestFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func TestCleanupDryRunListsAndWritesNothing(t *testing.T) {
	dataDir, fstab := cleanupCLIFixture(t)
	before := digestFile(t, fstab)

	res := runCLI(t, dependencies{}, "cleanup", "-fstab", fstab, "-data-dir", dataDir)
	if res.rc != 0 {
		t.Fatalf("dry-run rc=%d stderr=%s", res.rc, res.stderr)
	}
	if res.stderr != "" {
		t.Fatalf("dry-run stderr must be empty, got %q", res.stderr)
	}
	for _, want := range []string{
		"[CLEANUP] fstab /dev/disk/by-id/ata-cli -> /srv/naslo/space1",
		"[RETAINED] fstab /dev/sda1 -> /",
		"[NO_EFFECT] fstab /dev/disk/by-id/ata-pend -> /srv/naslo/pend",
		"[CLEANUP] fstab-backup ",
		"== CLEANUP PLAN:",
	} {
		if !strings.Contains(res.stdout, want) {
			t.Fatalf("dry-run stdout missing %q:\n%s", want, res.stdout)
		}
	}
	if digestFile(t, fstab) != before {
		t.Fatal("dry-run must not write the fstab")
	}
	if _, err := os.Lstat(fstab + ".naslo-20260101T000000000000000Z.bak"); err != nil {
		t.Fatal("dry-run must not remove backups")
	}
}

func TestCleanupConfirmRemovesOwnedOnly(t *testing.T) {
	dataDir, fstab := cleanupCLIFixture(t)

	res := runCLI(t, dependencies{}, "cleanup", "-fstab", fstab, "-data-dir", dataDir, "-confirm")
	if res.rc != 0 {
		t.Fatalf("confirm rc=%d stderr=%s", res.rc, res.stderr)
	}
	if !strings.Contains(res.stdout, "== CLEANUP DONE:") {
		t.Fatalf("confirm stdout missing footer:\n%s", res.stdout)
	}
	after, err := os.ReadFile(fstab)
	if err != nil {
		t.Fatalf("reread fstab: %v", err)
	}
	if strings.Contains(string(after), "ata-cli") {
		t.Fatalf("NAS entry survived: %s", after)
	}
	wantKept := "# head\n/dev/sda1 / ext4 noatime 0 1\n"
	if string(after) != wantKept {
		t.Fatalf("external content altered:\n got %q\nwant %q", after, wantKept)
	}
	if _, err := os.Lstat(fstab + ".naslo-20260101T000000000000000Z.bak"); err == nil {
		t.Fatal("NAS backup survived confirm run")
	}
	// 清理自身留下的 pre-cleanup 备份(0600)必须存在且含清理前内容。
	matches, _ := filepath.Glob(fstab + ".naslo-*.bak")
	// 路径无元字符,此处 glob 仅测试侧枚举;生产面走 ReadDir 词形判定。
	if len(matches) != 1 {
		t.Fatalf("want exactly 1 post-cleanup backup, got %v", matches)
	}
	b, err := os.ReadFile(matches[0])
	if err != nil || !strings.Contains(string(b), "ata-cli") {
		t.Fatalf("pre-cleanup backup content wrong: %q err=%v", b, err)
	}
}

func TestCleanupUnknownFlagRefuses(t *testing.T) {
	res := runCLI(t, dependencies{}, "cleanup", "-nope")
	if res.rc == 0 {
		t.Fatalf("unknown flag must refuse, rc=0 stdout=%q", res.stdout)
	}
	if res.stderr == "" {
		t.Fatal("refusal must carry a stderr reason")
	}
}
