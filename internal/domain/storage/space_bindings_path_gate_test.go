package storage

// space_bindings_path_gate_test.go — 绑定路径规范形域闸钉测(naslo-7r4y0,
// architecture.md §5.1「路径祖先关系使用规范化真实路径」):
//   - AdoptSpace 只收规范形绝对路径:filepath.IsAbs(p) 且
//     filepath.Clean(p) == p 的往返等价;非规范形(尾斜杠、重复斜杠、
//     相对路径、含 .. / . 段)typed SCHEMA_INVALID,零效应(不留绑定行、
//     不动空间行);
//   - 尾斜杠路径曾静默丢子空间继承(pathUnderAnchor 字面前缀判定下
//     "/a/b/" 不是 "/a/b/" 前缀的锚,继承 fail-closed 不可用性),域闸
//     把非规范形挡在唯一授权入口;
//   - 规范形路径的父子继承求值不回归:storage_grants_test.go 的
//     TestEffectiveStorageRWDirectAndInherited /
//     TestEffectiveStorageRWInheritanceResolvesRealPaths 既有钉测。

import (
	"context"
	"testing"

	"naslo/internal/errs"
)

func TestAdoptSpaceRejectsNonCanonicalBindingPaths(t *testing.T) {
	nonCanonical := map[string]string{
		"/mnt/tank/":  "trailing slash",
		"/mnt//tank":  "duplicate slash",
		"mnt/tank":    "relative path",
		"/mnt/../etc": "dotdot segment",
		"/mnt/./tank": "dot segment",
	}
	for path, why := range nonCanonical {
		t.Run(why, func(t *testing.T) {
			db := mustOpenDB(t)
			ctx := context.Background()
			s := mustCreateSpace(t, db, "gate")

			_, err := AdoptSpace(ctx, db, s.UID, s.EntityVersion, BindingSpec{
				Provider: "fslocal", FsUUID: "uuid-path-gate", Path: path,
			})
			if !errs.Is(err, errs.CodeSchemaInvalid) {
				t.Fatalf("adopt with non-canonical path %q err = %v, want SCHEMA_INVALID", path, err)
			}
			// 拒绝零效应:空间行原样(External、版本不动),绑定行不存在。
			got, _ := GetSpace(ctx, db, s.UID)
			if got.Management != ManagementExternal || got.EntityVersion != s.EntityVersion {
				t.Fatalf("rejected adopt mutated the space: %+v", got)
			}
			if _, err := GetBinding(ctx, db, s.UID); !errs.Is(err, errs.CodeNotFound) {
				t.Fatalf("binding left behind by rejected adopt: %v", err)
			}
		})
	}
}

// 规范形绝对路径仍被接受(域闸不误伤往返等价的合法形态,含根路径)。
func TestAdoptSpaceAcceptsCanonicalBindingPaths(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	for i, path := range []string{"/mnt/tank", "/"} {
		s := mustCreateSpace(t, db, "canon"+string(rune('a'+i)))
		if _, err := AdoptSpace(ctx, db, s.UID, s.EntityVersion, BindingSpec{
			Provider: "fslocal", FsUUID: "uuid-canon-" + string(rune('a'+i)), Path: path,
		}); err != nil {
			t.Fatalf("adopt with canonical path %q: %v", path, err)
		}
	}
}
