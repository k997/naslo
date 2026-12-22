package apps

// dataownership_test.go — naslo-ogxt9 钉测:customDataDir 的「应用自有
// 数据」销毁语义必须有机制保证。安装时用户可把数据目录指到早已存在的
// 宿主目录(§7 默认布局可换为已有路径);DeleteData 只凭行上的路径做
// os.RemoveAll 的旧行为会整树销毁 NAS 从未创建的内容。本文件钉三件事:
//
//   - NAS 亲自创建的 customDataDir 落属主标记(.naslo-app-data,含 app
//     UID),安装时写后读回;卸载后 DeleteData 照常销毁;
//   - pre-existing(安装前已存在)的 customDataDir 不落标记、字节零触碰;
//     其后 DeleteData typed 拒绝,既有文件原样;
//   - 标记属主易主(同目录被另一个 app 重装接管)后,旧 app 的 DeleteData
//     拒绝;拒删表把 /etc /home /var /usr 纳入(直接对 checkDestroyScope
//     钉,绝不拿真实系统根跑 DeleteData)。

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"naslo/internal/errs"
)

const dataOwnershipMarker = ".naslo-app-data"

// TestDeleteDataRefusesPreexistingCustomDataDir 是票面第一条验收的钉:
// customDataDir 指向带既有文件的临时目录装 app→卸载→DeleteData→既有
// 文件仍在 + typed 拒(修前该目录整树被 RemoveAll)。
func TestDeleteDataRefusesPreexistingCustomDataDir(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()

	custom := t.TempDir()
	precious := filepath.Join(custom, "photos", "keep.txt")
	writeFile(t, precious, "precious-family-photo")

	app, err := h.svc.Install(ctx, InstallSpec{
		Name: "media", Kind: KindGeneric, ComposeContent: composeV1,
		CustomDataDir: custom,
	})
	if err != nil {
		t.Fatalf("install with pre-existing custom dir: %v", err)
	}
	if !app.CustomDataDir || app.DataDir != filepath.Clean(custom) {
		t.Fatalf("custom data dir = %q (custom=%v), want the user-chosen path", app.DataDir, app.CustomDataDir)
	}
	// pre-existing 目录字节零触碰:不落属主标记。
	if _, serr := os.Stat(filepath.Join(custom, dataOwnershipMarker)); !errors.Is(serr, fs.ErrNotExist) {
		t.Fatalf("install wrote an ownership marker into a pre-existing directory: %v", serr)
	}

	h.installOkDownRuntime()
	if _, err := h.svc.Uninstall(ctx, app.UID, app.EntityVersion); err != nil {
		t.Fatalf("uninstall: %v", err)
	}
	_, err = h.svc.DeleteData(ctx, app.UID, app.EntityVersion+1, true)
	wantCode(t, err, errs.CodeDependencyBlocked)

	// 盘面:NAS 从未创建的内容原样。
	if b, rerr := os.ReadFile(precious); rerr != nil || string(b) != "precious-family-photo" {
		t.Fatalf("pre-existing user data was destroyed by DeleteData: %v (%q)", rerr, string(b))
	}
}

// TestDeleteDataRemovesNasCreatedCustomDataDir 钉标记的正向语义:目录由
// 本次安装创建 → 标记落盘且可读回 → 卸载后 DeleteData 照常销毁。
func TestDeleteDataRemovesNasCreatedCustomDataDir(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()

	custom := filepath.Join(t.TempDir(), "nas-created-data")
	app, err := h.svc.Install(ctx, InstallSpec{
		Name: "media", Kind: KindGeneric, ComposeContent: composeV1,
		CustomDataDir: custom,
	})
	if err != nil {
		t.Fatalf("install: %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(custom, dataOwnershipMarker))
	if err != nil {
		t.Fatalf("NAS-created custom dir carries no ownership marker: %v", err)
	}
	if !strings.Contains(string(raw), app.UID) {
		t.Fatalf("ownership marker %q does not name the installed app %s", string(raw), app.UID)
	}
	writeFile(t, filepath.Join(custom, "db.sqlite"), "rows")

	h.installOkDownRuntime()
	if _, err := h.svc.Uninstall(ctx, app.UID, app.EntityVersion); err != nil {
		t.Fatalf("uninstall: %v", err)
	}
	if _, err := h.svc.DeleteData(ctx, app.UID, app.EntityVersion+1, true); err != nil {
		t.Fatalf("delete NAS-owned custom data: %v", err)
	}
	if _, serr := os.Stat(custom); !errors.Is(serr, fs.ErrNotExist) {
		t.Fatalf("NAS-owned custom data dir still present after confirmed delete: %v", serr)
	}
}

// TestDeleteDataRefusesCustomDirOwnedByAnotherApp 钉标记的属主身份:同
// 目录被重装接管(标记改写为新 app UID)后,旧 app 的 DeleteData 不得把
// 新 app 的数据整树销毁。
func TestDeleteDataRefusesCustomDirOwnedByAnotherApp(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()

	custom := filepath.Join(t.TempDir(), "reused-data")
	first, err := h.svc.Install(ctx, InstallSpec{
		Name: "first", Kind: KindGeneric, ComposeContent: composeV1,
		CustomDataDir: custom,
	})
	if err != nil {
		t.Fatalf("first install: %v", err)
	}
	second, err := h.svc.Install(ctx, InstallSpec{
		Name: "second", Kind: KindGeneric, ComposeContent: composeV1,
		CustomDataDir: custom,
	})
	if err != nil {
		t.Fatalf("reinstall over NAS-owned custom dir must be accepted: %v", err)
	}
	writeFile(t, filepath.Join(custom, "second.db"), "second-app-data")

	h.installOkDownRuntime()
	if _, err := h.svc.Uninstall(ctx, first.UID, first.EntityVersion); err != nil {
		t.Fatalf("uninstall first: %v", err)
	}
	_, err = h.svc.DeleteData(ctx, first.UID, first.EntityVersion+1, true)
	wantCode(t, err, errs.CodeDependencyBlocked)
	if b, rerr := os.ReadFile(filepath.Join(custom, "second.db")); rerr != nil || string(b) != "second-app-data" {
		t.Fatalf("old app destroyed data now owned by another app: %v (%q)", rerr, string(b))
	}

	// 现属主照常销毁。
	if _, err := h.svc.Uninstall(ctx, second.UID, second.EntityVersion); err != nil {
		t.Fatalf("uninstall second: %v", err)
	}
	if _, err := h.svc.DeleteData(ctx, second.UID, second.EntityVersion+1, true); err != nil {
		t.Fatalf("delete second app data: %v", err)
	}
}

// TestCheckDestroyScopeRefusesSystemRoots 钉拒删表的四个系统根。直接对
// 范围守卫钉——绝不拿真实系统根跑 DeleteData(修前 checkDestroyScope
// 对这四个路径返回 nil,测试红)。
func TestCheckDestroyScopeRefusesSystemRoots(t *testing.T) {
	h := newHarness(t)
	for _, root := range []string{"/etc", "/home", "/var", "/usr"} {
		err := h.svc.checkDestroyScope(root)
		if !errs.Is(err, errs.CodeDependencyBlocked) {
			t.Errorf("checkDestroyScope(%q) = %v, want typed DEPENDENCY_BLOCKED", root, err)
		}
	}
	// 守卫不误伤普通路径:根下的具体应用目录仍可删除。
	if err := h.svc.checkDestroyScope("/home/alice/app-data"); err != nil {
		t.Fatalf("checkDestroyScope refused an ordinary directory under /home: %v", err)
	}
}
