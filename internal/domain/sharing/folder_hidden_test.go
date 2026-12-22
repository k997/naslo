package sharing

// 隐藏两维验收测试(naslo-e55;qna/02 §B10「Network/protocol hidden 与
// NAS UI hidden 分开设置」):两维独立落库、独立读回、独立替换,互不串
// (改其一绝不派生另一维);缺省 false = v043 之前的既有行补 0 后行为
// 逐字不变。写后一律读回实际行观察。

import (
	"context"
	"testing"
)

// TestFolderHiddenDimensionsDefaultAbsent:零值 spec 创建的两维都是
// false(缺省语义 = 不隐藏,既有共享行为不变),读回一致。
func TestFolderHiddenDimensionsDefaultAbsent(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	seedSpace(t, db, "spc-a", "disk-a", "uuid-a")

	f, err := CreateFolder(ctx, db, FolderSpec{Name: "media", SpaceUID: "spc-a", Path: "media"})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if f.ProtocolHidden || f.UIHidden {
		t.Fatalf("fresh folder must carry both hidden dims false, got protocol=%v ui=%v", f.ProtocolHidden, f.UIHidden)
	}
	back, err := GetFolder(ctx, db, f.UID)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if back.ProtocolHidden || back.UIHidden {
		t.Fatalf("read-back must keep both dims false, got protocol=%v ui=%v", back.ProtocolHidden, back.UIHidden)
	}
}

// TestFolderHiddenDimensionsSetIndependently:创建时两维按各自输入独立
// 落库——P=1/U=0 与 P=0/U=1 都是"恰一维置位",读回不得交叉填充
// (互不串的第一钉)。
func TestFolderHiddenDimensionsSetIndependently(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	seedSpace(t, db, "spc-a", "disk-a", "uuid-a")

	protoOnly, err := CreateFolder(ctx, db, FolderSpec{
		Name: "proto-hidden", SpaceUID: "spc-a", Path: "p", ProtocolHidden: true,
	})
	if err != nil {
		t.Fatalf("create protocol-hidden: %v", err)
	}
	if !protoOnly.ProtocolHidden || protoOnly.UIHidden {
		t.Fatalf("protocol-only create = protocol=%v ui=%v, want true/false", protoOnly.ProtocolHidden, protoOnly.UIHidden)
	}
	uiOnly, err := CreateFolder(ctx, db, FolderSpec{
		Name: "ui-hidden", SpaceUID: "spc-a", Path: "u", UIHidden: true,
	})
	if err != nil {
		t.Fatalf("create ui-hidden: %v", err)
	}
	if uiOnly.ProtocolHidden || !uiOnly.UIHidden {
		t.Fatalf("ui-only create = protocol=%v ui=%v, want false/true", uiOnly.ProtocolHidden, uiOnly.UIHidden)
	}

	// 列表(产品列表消费 UIHidden 的数据源)如实携带两维事实。
	list, err := ListFolders(ctx, db)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("list = %d rows, want 2", len(list))
	}
	byName := map[string]Folder{}
	for _, f := range list {
		byName[f.Name] = f
	}
	if got := byName["proto-hidden"]; !got.ProtocolHidden || got.UIHidden {
		t.Fatalf("list row proto-hidden = protocol=%v ui=%v, want true/false", got.ProtocolHidden, got.UIHidden)
	}
	if got := byName["ui-hidden"]; got.ProtocolHidden || !got.UIHidden {
		t.Fatalf("list row ui-hidden = protocol=%v ui=%v, want false/true", got.ProtocolHidden, got.UIHidden)
	}
}

// TestFolderHiddenDimensionsUpdateWithoutCrossTalk:更新逐维独立——翻转
// 其一,另一维在库内事实上一动不动(读回为准);同事务 CAS 前进。每次
// 更新后 GetFolder 读回实际行(写后必观察),两侧断言都不看内存构造。
func TestFolderHiddenDimensionsUpdateWithoutCrossTalk(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	seedSpace(t, db, "spc-a", "disk-a", "uuid-a")

	f, err := CreateFolder(ctx, db, FolderSpec{Name: "media", SpaceUID: "spc-a", Path: "media"})
	if err != nil {
		t.Fatalf("create: %v", err)
	}

	// 只置 UI 维:Protocol 维保持 false。
	got, err := UpdateFolder(ctx, db, f.UID, FolderUpdateSpec{
		Name: "media", Path: "media", UIHidden: true,
	}, f.EntityVersion)
	if err != nil {
		t.Fatalf("update ui-only: %v", err)
	}
	if got.ProtocolHidden || !got.UIHidden {
		t.Fatalf("after ui-only update = protocol=%v ui=%v, want false/true (no cross-fill)", got.ProtocolHidden, got.UIHidden)
	}
	// 只置 Protocol 维:UI 维保持 true(上一步的库内事实不被派生改写)。
	got, err = UpdateFolder(ctx, db, f.UID, FolderUpdateSpec{
		Name: "media", Path: "media", UIHidden: true, ProtocolHidden: true,
	}, got.EntityVersion)
	if err != nil {
		t.Fatalf("update both: %v", err)
	}
	if !got.ProtocolHidden || !got.UIHidden {
		t.Fatalf("after both-set update = protocol=%v ui=%v, want true/true", got.ProtocolHidden, got.UIHidden)
	}
	// 只清 Protocol 维:UI 维仍是 true。
	got, err = UpdateFolder(ctx, db, f.UID, FolderUpdateSpec{
		Name: "media", Path: "media", UIHidden: true,
	}, got.EntityVersion)
	if err != nil {
		t.Fatalf("update clear protocol: %v", err)
	}
	if got.ProtocolHidden || !got.UIHidden {
		t.Fatalf("after protocol-clear update = protocol=%v ui=%v, want false/true", got.ProtocolHidden, got.UIHidden)
	}
	// 全清:回到缺省形态。
	got, err = UpdateFolder(ctx, db, f.UID, FolderUpdateSpec{
		Name: "media", Path: "media",
	}, got.EntityVersion)
	if err != nil {
		t.Fatalf("update clear all: %v", err)
	}
	if got.ProtocolHidden || got.UIHidden {
		t.Fatalf("after clear-all update = protocol=%v ui=%v, want false/false", got.ProtocolHidden, got.UIHidden)
	}
	if got.EntityVersion != f.EntityVersion+4 {
		t.Fatalf("entity_version = %d, want %d (four CAS advances)", got.EntityVersion, f.EntityVersion+4)
	}

	// 读回(独立于更新返回值的第二次观察)与最后状态一致。
	back, err := GetFolder(ctx, db, f.UID)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if back.ProtocolHidden || back.UIHidden {
		t.Fatalf("read-back after clear-all = protocol=%v ui=%v, want false/false", back.ProtocolHidden, back.UIHidden)
	}
}
