package zfs

import (
	"context"
	"path/filepath"
	"testing"

	storage "naslo/internal/domain/storage"
	"naslo/internal/errs"
	"naslo/internal/sqlite"
)

// neverSigningCaps 恢复用替身:测试把零值 Caps 接进域签字端口后,收尾把
// 端口恢复到 fail-closed(storage.failClosedSpaceQuotaCaps 未导出,以等价
// 语义的本地替身恢复,不污染同进程后续测试)。
type neverSigningCaps struct{}

func (neverSigningCaps) SupportsSpaceQuota(string) bool { return false }

func TestQuotaCapsSignature(t *testing.T) {
	// 零值 Caps(执行腿缺席)对一切 provider 不签字(naslo-3nzv)。
	caps := Caps{}
	if caps.SupportsSpaceQuota(storage.BackendZFS) {
		t.Fatal("zero-value Caps must NOT sign: the enforcement leg is absent and a signature without enforcement is NAS metadata, not a limit")
	}
	for _, other := range []string{storage.BackendMDADM, storage.BackendLVM, storage.BackendBtrfs,
		storage.BackendMergerfs, "ext4", "xfs", ""} {
		if caps.SupportsSpaceQuota(other) {
			t.Fatalf("provider %q must NOT be signed (only zfs natively enforces the space bound)", other)
		}
	}
	// 编译期钉:本类型结构性满足域端口(端口改形时编译红)。
	var _ storage.SpaceQuotaCapabilities = Caps{}
}

// stubSpaceQuotaEnforcement 是执行端口的测试替身(0t4.3 实装前的形状钉;
// 驱动语义归域 SetQuota 面,本测只钉签字的执行腿前置)。
type stubSpaceQuotaEnforcement struct{}

func (stubSpaceQuotaEnforcement) EnforceSpaceQuota(context.Context, storage.Binding, *int64) error {
	return nil
}

// TestWiredCapsSignsOnlyZFS — 执行腿在位(NewCaps)时签字面恢复本义:
// 仅对 zfs 绑定签字,其余后端不签。
func TestWiredCapsSignsOnlyZFS(t *testing.T) {
	caps := NewCaps(stubSpaceQuotaEnforcement{})
	if !caps.SupportsSpaceQuota(storage.BackendZFS) {
		t.Fatal("zfs bindings must be signed when the enforcement leg is wired (natively enforced)")
	}
	for _, other := range []string{storage.BackendMDADM, storage.BackendLVM, storage.BackendBtrfs,
		storage.BackendMergerfs, "ext4", "xfs", ""} {
		if caps.SupportsSpaceQuota(other) {
			t.Fatalf("provider %q must NOT be signed (only zfs natively enforces the space bound)", other)
		}
	}
}

// TestUnwiredCapsKeepsSpaceQuotaRegistrationUnsupported — naslo-3nzv 修前
// 红竖切:零值 Caps(zfs.Caps 报告支持原生配额、执行端口未接线)被
// SetSpaceQuotaCapabilities 接进域后,SPACE 层登记必须保持 typed
// UNSUPPORTED。修前 Caps{} 即对 zfs 绑定签字 → 登记落行 → NAS 元数据
// 声明已限而后端未限(§5.1「两套真相禁止」)→ 本测红。
func TestUnwiredCapsKeepsSpaceQuotaRegistrationUnsupported(t *testing.T) {
	db, err := sqlite.Open(sqlite.Config{
		Path:      filepath.Join(t.TempDir(), "control.db"),
		Bootstrap: true,
	})
	if err != nil {
		t.Fatalf("open control db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	ctx := context.Background()

	space, err := storage.CreateSpace(ctx, db, storage.SpaceSpec{Name: "zfs-quota-space"})
	if err != nil {
		t.Fatalf("create space: %v", err)
	}
	if _, err := storage.AdoptSpace(ctx, db, space.UID, 1, storage.BindingSpec{
		Provider: storage.BackendZFS, FsUUID: "fsuuid-zfs",
	}); err != nil {
		t.Fatalf("adopt zfs binding: %v", err)
	}
	storage.SetSpaceQuotaCapabilities(Caps{})
	t.Cleanup(func() { storage.SetSpaceQuotaCapabilities(neverSigningCaps{}) })

	_, err = storage.SetQuota(ctx, db, storage.QuotaSpec{
		Layer: string(storage.QuotaLayerSpace), SubjectUID: space.UID, LimitBytes: 1 << 30,
	}, 0)
	if !errs.Is(err, errs.CodeUnsupported) {
		t.Fatalf("space-layer quota under an unwired caps: want UNSUPPORTED, got %v", err)
	}
}
