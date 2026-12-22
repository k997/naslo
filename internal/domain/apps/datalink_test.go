package apps

// datalink_test.go — naslo-3tnw6 钉测:数据目录根的销毁形态必须可证。
// 记录在案的 data_dir 在安装与销毁之间可能被换成指向别处的符号链接
// (需宿主写权):os.RemoveAll 对 symlink 根只摘链接不触目标,而销毁后
// 的缺席观察会把「链接缺席」误证为「数据缺席」——data_absent=true 落账
// 而 linked tree 原地存活,审计承诺失真。本文件钉三件事:
//
//   - custom(带属主标记)根换成 symlink 后 DeleteData typed 拒、行不
//     结算、链接与目标数据原样;
//   - 默认布局根换成 symlink 后同款拒绝(不走标记门,同一销毁形态门
//     必须都拦);
//   - 安装面同样不读穿:symlink 形状的 customDataDir 在安装时 typed 拒,
//     目标目录字节零触碰(不落标记、不建目录)。

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"naslo/internal/errs"
)

// TestDeleteDataRefusesSymlinkDataRoot 是票面钉测:真实目录落属主标记 →
// 把根换成指向另一有数据目录的 symlink → DeleteData typed 拒、行不结算、
// 目标目录数据原样(修前 RemoveAll 只摘链接,结算 data_absent=true)。
func TestDeleteDataRefusesSymlinkDataRoot(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()

	custom := filepath.Join(t.TempDir(), "app-data")
	app, err := h.svc.Install(ctx, InstallSpec{
		Name: "media", Kind: KindGeneric, ComposeContent: composeV1,
		CustomDataDir: custom,
	})
	if err != nil {
		t.Fatalf("install: %v", err)
	}
	if _, serr := os.Stat(filepath.Join(custom, dataOwnershipMarker)); serr != nil {
		t.Fatalf("ownership marker missing after install: %v", serr)
	}

	// 换根:真实目录 → 指向另一棵有数据目录树的符号链接。
	target := filepath.Join(t.TempDir(), "elsewhere")
	writeFile(t, filepath.Join(target, "keep.txt"), "target-survives-here")
	if rerr := os.RemoveAll(custom); rerr != nil {
		t.Fatalf("remove the real root for the swap: %v", rerr)
	}
	if serr := os.Symlink(target, custom); serr != nil {
		t.Fatalf("swap root to symlink: %v", serr)
	}

	h.installOkDownRuntime()
	uninstalled, err := h.svc.Uninstall(ctx, app.UID, app.EntityVersion)
	if err != nil {
		t.Fatalf("uninstall: %v", err)
	}
	_, err = h.svc.DeleteData(ctx, app.UID, uninstalled.EntityVersion, true)
	wantCode(t, err, errs.CodeDependencyBlocked)
	var e *errs.Error
	if !errors.As(err, &e) || e.Details["reason"] != "symlink_root" {
		t.Fatalf("refusal must carry the independent reason word symlink_root, got %+v", e)
	}

	// 行不结算:data_destroyed_at 不落、版本不动(修前结算 v+1)。
	cur, gerr := h.svc.GetApp(ctx, app.UID)
	if gerr != nil {
		t.Fatalf("reload: %v", gerr)
	}
	if !cur.DataDestroyedAt.IsZero() || cur.EntityVersion != uninstalled.EntityVersion {
		t.Fatalf("row settled on a refused delete: destroyed_at zero=%v version=%d, want zero/%d",
			cur.DataDestroyedAt.IsZero(), cur.EntityVersion, uninstalled.EntityVersion)
	}
	// 盘面:链接未被摘除,目标目录数据原样。
	if info, serr := os.Lstat(custom); serr != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("symlink root removed or altered by the refused delete: %v", serr)
	}
	if b, rerr := os.ReadFile(filepath.Join(target, "keep.txt")); rerr != nil || string(b) != "target-survives-here" {
		t.Fatalf("linked-tree data did not survive the refused delete: %v (%q)", rerr, string(b))
	}
}

// TestDeleteDataRefusesSymlinkDefaultDataDir 钉默认布局同形状:默认布局
// 不走属主标记门,但销毁形态门是同一道——DataRoot/<uid> 被换成 symlink
// 后 DeleteData 同样 typed 拒,绝不 RemoveAll。
func TestDeleteDataRefusesSymlinkDefaultDataDir(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()

	app := h.mustInstall("media", composeV1)
	writeFile(t, filepath.Join(app.DataDir, "db.sqlite"), "rows")
	target := filepath.Join(t.TempDir(), "elsewhere")
	writeFile(t, filepath.Join(target, "keep.txt"), "target-data")
	if rerr := os.RemoveAll(app.DataDir); rerr != nil {
		t.Fatalf("remove the real root for the swap: %v", rerr)
	}
	if serr := os.Symlink(target, app.DataDir); serr != nil {
		t.Fatalf("swap default data dir to symlink: %v", serr)
	}

	h.installOkDownRuntime()
	uninstalled, err := h.svc.Uninstall(ctx, app.UID, app.EntityVersion)
	if err != nil {
		t.Fatalf("uninstall: %v", err)
	}
	_, err = h.svc.DeleteData(ctx, app.UID, uninstalled.EntityVersion, true)
	wantCode(t, err, errs.CodeDependencyBlocked)

	cur, gerr := h.svc.GetApp(ctx, app.UID)
	if gerr != nil {
		t.Fatalf("reload: %v", gerr)
	}
	if !cur.DataDestroyedAt.IsZero() || cur.EntityVersion != uninstalled.EntityVersion {
		t.Fatalf("row settled on a refused delete: destroyed_at zero=%v version=%d",
			cur.DataDestroyedAt.IsZero(), cur.EntityVersion)
	}
	if info, serr := os.Lstat(app.DataDir); serr != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("symlink root removed or altered by the refused delete: %v", serr)
	}
	if b, rerr := os.ReadFile(filepath.Join(target, "keep.txt")); rerr != nil || string(b) != "target-data" {
		t.Fatalf("linked-tree data did not survive the refused delete: %v (%q)", rerr, string(b))
	}
}

// TestInstallRefusesSymlinkCustomDataDir 钉安装面的 Lstat 语义:存在性
// 判定不读穿,symlink 形状的 customDataDir 在安装时 typed 拒——NAS 不在
// 它无法拥有的目录形状上落标记,更不通过链接写目标。
func TestInstallRefusesSymlinkCustomDataDir(t *testing.T) {
	h := newHarness(t)

	target := filepath.Join(t.TempDir(), "real-data")
	writeFile(t, filepath.Join(target, "keep.txt"), "user-data")
	link := filepath.Join(t.TempDir(), "link-dir")
	if serr := os.Symlink(target, link); serr != nil {
		t.Fatalf("symlink: %v", serr)
	}

	_, err := h.svc.Install(context.Background(), InstallSpec{
		Name: "media", Kind: KindGeneric, ComposeContent: composeV1,
		CustomDataDir: link,
	})
	if !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("install through symlink data dir = %v, want SCHEMA_INVALID", err)
	}
	// 目标字节零触碰:不读穿、不落标记、不建目录。
	if b, rerr := os.ReadFile(filepath.Join(target, "keep.txt")); rerr != nil || string(b) != "user-data" {
		t.Fatalf("target data touched through the symlink: %v (%q)", rerr, string(b))
	}
	entries, rerr := os.ReadDir(target)
	if rerr != nil || len(entries) != 1 {
		t.Fatalf("install wrote through the symlink: %d entries err=%v, want the 1 pre-existing file", len(entries), rerr)
	}
}
