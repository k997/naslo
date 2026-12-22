package sharing

// UpdateFolder 验收测试(naslo-o8h):PUT 全量替换(改名/改路径/改
// ReadOnly)的准入与 CAS——重叠自我除外(rebind 形状)、撞名墓碑
// ALREADY_EXISTS、stale 版本 typed 冲突、墓碑更新 DEPENDENCY_BLOCKED、
// 空间不可改(FolderUpdateSpec 无该字段)。写后一律读回实际行观察。

import (
	"context"
	"errors"
	"testing"

	"naslo/internal/errs"
)

// TestFolderUpdateRoundTrip 钉全量替换的落库事实:改名/改路径/翻转
// ReadOnly 都生效,entity_version 前进,返回值是同一事务读回的库内行
// (与再读一致)。
func TestFolderUpdateRoundTrip(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	seedSpace(t, db, "spc-a", "disk-a", "uuid-a")

	f, err := CreateFolder(ctx, db, FolderSpec{Name: "media", SpaceUID: "spc-a", Path: "media", ReadOnly: false})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	updated, err := UpdateFolder(ctx, db, f.UID, FolderUpdateSpec{
		Name: "  Media-Library  ", Path: "/media//library/./", ReadOnly: true,
	}, f.EntityVersion)
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if updated.Name != "Media-Library" || updated.Path != "media/library" || !updated.ReadOnly {
		t.Fatalf("updated row: %+v", updated)
	}
	if updated.EntityVersion != f.EntityVersion+1 {
		t.Fatalf("entity_version = %d, want %d (CAS advance)", updated.EntityVersion, f.EntityVersion+1)
	}
	if updated.SpaceUID != f.SpaceUID || updated.Status != FolderActive {
		t.Fatalf("space/status must be untouched: %+v", updated)
	}
	// 写后必观察:再读一次,与返回值一致。
	back, err := GetFolder(ctx, db, f.UID)
	if err != nil {
		t.Fatalf("re-read: %v", err)
	}
	if back != updated {
		t.Fatalf("re-read mismatch: %+v vs %+v", back, updated)
	}
}

// TestFolderUpdateAdmission 钉更新准入:空名/坏路径 typed SCHEMA_INVALID;
// 新路径与兄弟 Active folder 重叠是 DEPENDENCY_BLOCKED,但自身旧路径段内
// 移动(子孙换到兄弟位置之外)放行——rebind 的自我除外形状;改名撞墓碑
// 保留名是 ALREADY_EXISTS。
func TestFolderUpdateAdmission(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	seedSpace(t, db, "spc-a", "disk-a", "uuid-a")

	f, err := CreateFolder(ctx, db, FolderSpec{Name: "media", SpaceUID: "spc-a", Path: "media"})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	sibling, err := CreateFolder(ctx, db, FolderSpec{Name: "docs", SpaceUID: "spc-a", Path: "docs"})
	if err != nil {
		t.Fatalf("create sibling: %v", err)
	}

	for name, spec := range map[string]FolderUpdateSpec{
		"empty name":  {Name: "  ", Path: "media/x"},
		"path escape": {Name: "media", Path: "../x"},
	} {
		if _, err := UpdateFolder(ctx, db, f.UID, spec, f.EntityVersion); !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Errorf("%s: err = %v, want SCHEMA_INVALID", name, err)
		}
	}
	// 重叠:media 更新为 docs 的子孙——typed DEPENDENCY_BLOCKED。
	if _, err := UpdateFolder(ctx, db, f.UID, FolderUpdateSpec{Name: "media", Path: "docs/sub"}, f.EntityVersion); !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Errorf("overlap rebind: err = %v, want DEPENDENCY_BLOCKED", err)
	}
	// 自我除外:media 换到自己旧路径的兄弟段(media2)放行(旧路径重叠
	// 自身不算)。
	updated, err := UpdateFolder(ctx, db, f.UID, FolderUpdateSpec{Name: "media", Path: "media2"}, f.EntityVersion)
	if err != nil {
		t.Errorf("self-excluded rebind refused: %v", err)
	} else {
		f = updated // CAS 计数前进,后续用读回的版本
	}
	// 改名撞墓碑保留名:ALREADY_EXISTS。
	if err := DeleteFolder(ctx, db, sibling.UID, sibling.EntityVersion, ""); err != nil {
		t.Fatalf("delete sibling: %v", err)
	}
	_, err = UpdateFolder(ctx, db, f.UID, FolderUpdateSpec{Name: "docs", Path: "media2"}, f.EntityVersion)
	var e *errs.Error
	if !errors.As(err, &e) || e.Code != errs.CodeAlreadyExists {
		t.Fatalf("rename into tombstone name: err = %v, want ALREADY_EXISTS", err)
	}
}

// TestFolderUpdateCAS 钉乐观并发与墓碑:stale 版本 typed
// RESOURCE_VERSION_CONFLICT 携带当前版本且行原样;行不存在 NOT_FOUND;
// 对墓碑的更新是 DEPENDENCY_BLOCKED(墓碑冻结,更新不能穿过 CAS)。
func TestFolderUpdateCAS(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	seedSpace(t, db, "spc-a", "disk-a", "uuid-a")

	f, err := CreateFolder(ctx, db, FolderSpec{Name: "media", SpaceUID: "spc-a", Path: "media", ReadOnly: false})
	if err != nil {
		t.Fatalf("create: %v", err)
	}

	spec := FolderUpdateSpec{Name: "media", Path: "media", ReadOnly: true}
	if _, err := UpdateFolder(ctx, db, f.UID, spec, f.EntityVersion+1); !errs.Is(err, errs.CodeVersionConflict) {
		t.Fatalf("stale update: err = %v, want RESOURCE_VERSION_CONFLICT", err)
	}
	got, _ := GetFolder(ctx, db, f.UID)
	if got.ReadOnly || got.EntityVersion != f.EntityVersion {
		t.Fatalf("stale update mutated the row: %+v", got)
	}
	if _, err := UpdateFolder(ctx, db, "shf-missing", spec, 1); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("update missing: err = %v, want NOT_FOUND", err)
	}
	if err := DeleteFolder(ctx, db, f.UID, f.EntityVersion, ""); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := UpdateFolder(ctx, db, f.UID, spec, f.EntityVersion+1); !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("tombstone update: err = %v, want DEPENDENCY_BLOCKED", err)
	}
}
