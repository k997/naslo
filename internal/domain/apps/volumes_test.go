package apps

// volumes_test.go — volume 映射钉测(naslo-6xx.2):映射到 Storage
// Space/Active SharedFolder;存在性是 typed 事实(墓碑共享与缺席空间
// 都是 NOT_FOUND);同应用同 target 是确定性冲突;映射只服务 Active 应用。

import (
	"context"
	"testing"

	"naslo/internal/errs"
)

func TestAddVolumeSpaceMapping(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	seedSpace(t, h.db, "spc-a", "disk-a")
	app := h.mustInstall("jellyfin", composeV1)

	v, err := h.svc.AddVolume(ctx, app.UID, VolumeSpec{
		Target: "/config", RefKind: RefSpace, RefUID: "spc-a", RefPath: "media/jellyfin",
	})
	if err != nil {
		t.Fatalf("add volume: %v", err)
	}
	if v.UID[:7] != "appvol-" || v.AppUID != app.UID || v.RefPath != "media/jellyfin" {
		t.Fatalf("volume row = %+v", v)
	}

	list, err := h.svc.ListVolumes(ctx, app.UID)
	if err != nil || len(list) != 1 || list[0].UID != v.UID {
		t.Fatalf("list volumes = %+v err=%v", list, err)
	}

	// 同应用同 target:UNIQUE 是权威,typed ALREADY_EXISTS。
	_, err = h.svc.AddVolume(ctx, app.UID, VolumeSpec{Target: "/config", RefKind: RefSpace, RefUID: "spc-a"})
	wantCode(t, err, "ALREADY_EXISTS")

	// 同 target 不同应用:互不妨碍。(fixture 是可解析的 compose:
	// naslo-bvc 起 Install 经窄适配层预检,无 image 的服务在准入即拒。)
	other := h.mustInstall("syncthing", "services:\n  sync:\n    image: syncthing:1.27\n")
	if _, err := h.svc.AddVolume(ctx, other.UID, VolumeSpec{Target: "/config", RefKind: RefSpace, RefUID: "spc-a"}); err != nil {
		t.Fatalf("same target on another app refused: %v", err)
	}
}

func TestAddVolumeWholeSpaceMapping(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	seedSpace(t, h.db, "spc-a", "disk-a")
	app := h.mustInstall("jellyfin", composeV1)

	v, err := h.svc.AddVolume(ctx, app.UID, VolumeSpec{Target: "/media", RefKind: RefSpace, RefUID: "spc-a"})
	if err != nil {
		t.Fatalf("whole-space mapping: %v", err)
	}
	if v.RefPath != "" {
		t.Fatalf("whole-space mapping recorded a ref path %q", v.RefPath)
	}
}

func TestAddVolumeFolderMappingRequiresActiveFolder(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	seedSpace(t, h.db, "spc-a", "disk-a")
	seedFolder(t, h.db, "shf-live", "media", "spc-a", "Active")
	seedFolder(t, h.db, "shf-gone", "old-media", "spc-a", "Deleted")
	app := h.mustInstall("jellyfin", composeV1)

	if _, err := h.svc.AddVolume(ctx, app.UID, VolumeSpec{Target: "/media", RefKind: RefFolder, RefUID: "shf-live"}); err != nil {
		t.Fatalf("active folder mapping: %v", err)
	}
	// 墓碑共享是悬空引用。
	_, err := h.svc.AddVolume(ctx, app.UID, VolumeSpec{Target: "/old", RefKind: RefFolder, RefUID: "shf-gone"})
	wantCode(t, err, "NOT_FOUND")
	// 缺席共享。
	_, err = h.svc.AddVolume(ctx, app.UID, VolumeSpec{Target: "/x", RefKind: RefFolder, RefUID: "shf-none"})
	wantCode(t, err, "NOT_FOUND")
	// 缺席空间。
	_, err = h.svc.AddVolume(ctx, app.UID, VolumeSpec{Target: "/data", RefKind: RefSpace, RefUID: "spc-none"})
	wantCode(t, err, "NOT_FOUND")
}

func TestAddVolumeRequiresActiveApp(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	seedSpace(t, h.db, "spc-a", "disk-a")
	app := h.mustInstall("jellyfin", composeV1)
	h.installOkDownRuntime()
	if _, err := h.svc.Uninstall(ctx, app.UID, app.EntityVersion); err != nil {
		t.Fatalf("uninstall: %v", err)
	}
	_, err := h.svc.AddVolume(ctx, app.UID, VolumeSpec{Target: "/media", RefKind: RefSpace, RefUID: "spc-a"})
	wantCode(t, err, "DEPENDENCY_BLOCKED")
	// 缺席应用是 NOT_FOUND,不是空成功。
	_, err = h.svc.AddVolume(ctx, "app-none", VolumeSpec{Target: "/media", RefKind: RefSpace, RefUID: "spc-a"})
	wantCode(t, err, "NOT_FOUND")
}

func TestVolumeSpecValidation(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	seedSpace(t, h.db, "spc-a", "disk-a")
	app := h.mustInstall("jellyfin", composeV1)

	cases := []struct {
		name string
		spec VolumeSpec
		code string
	}{
		{"relative target", VolumeSpec{Target: "config", RefKind: RefSpace, RefUID: "spc-a"}, "SCHEMA_INVALID"},
		{"missing ref", VolumeSpec{Target: "/config", RefKind: RefSpace, RefUID: "  "}, "SCHEMA_INVALID"},
		{"unknown ref kind", VolumeSpec{Target: "/config", RefKind: "Bind", RefUID: "spc-a"}, "SCHEMA_INVALID"},
		{"folder with ref path", VolumeSpec{Target: "/m", RefKind: RefFolder, RefUID: "shf-x", RefPath: "a"}, "SCHEMA_INVALID"},
		{"space path traversal", VolumeSpec{Target: "/m", RefKind: RefSpace, RefUID: "spc-a", RefPath: "../escape"}, "SCHEMA_INVALID"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := h.svc.AddVolume(ctx, app.UID, tc.spec)
			wantCode(t, err, errs.Code(tc.code))
		})
	}
}

func TestRemoveVolume(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	seedSpace(t, h.db, "spc-a", "disk-a")
	app := h.mustInstall("jellyfin", composeV1)
	v, err := h.svc.AddVolume(ctx, app.UID, VolumeSpec{Target: "/config", RefKind: RefSpace, RefUID: "spc-a"})
	if err != nil {
		t.Fatalf("add volume: %v", err)
	}

	if err := h.svc.RemoveVolume(ctx, app.UID, v.UID); err != nil {
		t.Fatalf("remove volume: %v", err)
	}
	// 二次移除:零行是 typed NOT_FOUND(RowsAffected 两段式)。
	if err := h.svc.RemoveVolume(ctx, app.UID, v.UID); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("second remove err=%v, want NOT_FOUND", err)
	}
	list, lerr := h.svc.ListVolumes(ctx, app.UID)
	if lerr != nil || len(list) != 0 {
		t.Fatalf("list after remove = %+v err=%v", list, lerr)
	}
}
