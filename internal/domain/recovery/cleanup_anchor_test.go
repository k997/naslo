package recovery

// cleanup_anchor_test.go — ApplyCleanup 的 preview→confirm 决策锚(naslo-hc5x5)。
// 与 Reset 的 digest 锚(reset.go)/RestoreOffline 的 manifest 锚(restore.go)
// 同一裁决:操作员确认过的世界与执行时的世界必须是同一个;漂移 = typed 409
// 要求重新盘点,绝不按台账旧决策撤当前世界(决策世界可能已不是操作员
// 确认过的那个——即使归属证据没变,风险与授权也已脱锚)。

import (
	"context"
	"os"
	"strings"
	"testing"

	"naslo/internal/errs"
)

// 漂移腿:preview 后 fstab 被外部重写(台账命中的 (device,mountpoint)
// 原样保留,整个文件字节已变),ApplyCleanup 必须 typed 409 且现场零
// 变更,不得按旧决策撤当前世界。
func TestApplyCleanupRejectsFstabDriftSincePreview(t *testing.T) {
	dataDir, fstabPath := newCleanupEnv(t, []claimRow{
		{UID: "mnt-applied-present", Device: "/dev/disk/by-id/ata-fake", MountPoint: "/srv/naslo/space1", State: "APPLIED"},
	})
	plan, err := PlanCleanup(context.Background(), dataDir, fstabPath)
	if err != nil {
		t.Fatalf("PlanCleanup: %v", err)
	}

	// preview 之后、confirm 之前:外部管理员/工具重写 fstab——NAS 条目
	// 仍在但注释重排+新增外部行,字节内容已不是预览时的那份。
	drifted := cleanupFSTabFixture + "# external tool rewrote this file after preview\n"
	writeFileForTest(t, fstabPath, drifted, 0o644)

	receipt, err := ApplyCleanup(context.Background(), plan)
	if !errsIs(err, errs.CodeVersionConflict) {
		t.Fatalf("ApplyCleanup on drifted fstab: want CodeVersionConflict, got %v (receipt %+v)", err, receipt)
	}
	// 现场零变更:漂移后的内容逐字节保留(撤除未执行)。
	after := string(mustRead(t, fstabPath))
	if after != drifted {
		t.Fatalf("drifted fstab mutated by rejected cleanup:\n%s", after)
	}
}

// 锚缺席腿:可撤项存在但没有决策锚(旧形状 plan 反序列化/构造遗漏)→
// typed 拒绝要求重新盘点,绝不无锚执行破坏性撤除。
func TestApplyCleanupRequiresPreviewAnchor(t *testing.T) {
	dataDir, fstabPath := newCleanupEnv(t, []claimRow{
		{UID: "mnt-applied-present", Device: "/dev/disk/by-id/ata-fake", MountPoint: "/srv/naslo/space1", State: "APPLIED"},
	})
	plan, err := PlanCleanup(context.Background(), dataDir, fstabPath)
	if err != nil {
		t.Fatalf("PlanCleanup: %v", err)
	}
	plan.FSTabAnchor = "" // 模拟锚缺席

	if _, err := ApplyCleanup(context.Background(), plan); !errsIs(err, errs.CodeSchemaInvalid) {
		t.Fatalf("ApplyCleanup without anchor: want CodeSchemaInvalid, got %v", err)
	}
	// 现场零变更:NAS 条目原样保留。
	after := string(mustRead(t, fstabPath))
	if !strings.Contains(after, "ata-fake") {
		t.Fatalf("NAS entry removed without anchor gate:\n%s", after)
	}
}

// 缺席锚腿:preview 时 fstab 缺席 → anchor=absent 词面;无可撤项的执行
// 不触锚门,幂等空回执(合法现场不受影响)。
func TestPlanCleanupAnchorsAbsentFstab(t *testing.T) {
	dataDir, fstabPath := newCleanupEnv(t, nil)
	if err := os.Remove(fstabPath); err != nil {
		t.Fatalf("remove fixture fstab: %v", err)
	}
	plan, err := PlanCleanup(context.Background(), dataDir, fstabPath)
	if err != nil {
		t.Fatalf("PlanCleanup: %v", err)
	}
	if plan.FSTabAnchor != anchorAbsent {
		t.Fatalf("absent fstab anchor = %q, want %q", plan.FSTabAnchor, anchorAbsent)
	}
	receipt, err := ApplyCleanup(context.Background(), plan)
	if err != nil {
		t.Fatalf("ApplyCleanup with absent-fstab plan: %v", err)
	}
	if receipt.FSTabEntries != 0 || receipt.Backups != 0 {
		t.Fatalf("unexpected actions on absent-fstab plan: %+v", receipt)
	}
}
