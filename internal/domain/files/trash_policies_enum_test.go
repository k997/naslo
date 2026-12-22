//go:build linux

package files

// trash_policies_enum_test.go — EnabledTrashPolicies 枚举读的钉测
// (naslo-atbqu,35lga 裁决票 A 的域侧枚举缝):只回 enabled=1 的策略行
// (folder_uid 字典序),停用行(enabled=0)诚实缺席——停用保留既有条目
// (原则 8),但停用的 folder 不再是合法入站解析面;空账本回空集不是错
// 误;行携带启用时钉住的 (spaceUID, anchorRel) 与库内事实一致(写后读回
// 同一事实,不以内存构造应答)。

import "testing"

func TestEnabledTrashPoliciesEnumeratesEnabledRowsOnly(t *testing.T) {
	f := newTrashFixture(t, Config{})
	if err := f.svc.EnableTrash(t.Context(), "folder-a", testRootID, ""); err != nil {
		t.Fatalf("EnableTrash: %v", err)
	}
	if err := f.svc.EnableTrash(t.Context(), "folder-b", testRootID, ""); err != nil {
		t.Fatalf("EnableTrash: %v", err)
	}
	// 停用 folder-b:既有条目保留,但策略行退出启用集。
	if err := f.svc.DisableTrash(t.Context(), "folder-b", "usr-actor"); err != nil {
		t.Fatalf("DisableTrash: %v", err)
	}
	// folder-c 带非空锚启用:枚举行原样携带库内钉住的 (space, anchor)。
	if err := f.svc.EnableTrash(t.Context(), "folder-c", testRootID, "docs"); err != nil {
		t.Fatalf("EnableTrash: %v", err)
	}

	rows, err := f.svc.EnabledTrashPolicies(t.Context())
	if err != nil {
		t.Fatalf("EnabledTrashPolicies: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("rows = %+v, want only the enabled rows (folder-a, folder-c)", rows)
	}
	if rows[0].FolderUID != "folder-a" || rows[0].SpaceUID != testRootID || rows[0].AnchorRel != "" {
		t.Fatalf("row[0] = %+v, want folder-a on %s with the whole-root anchor", rows[0], testRootID)
	}
	if rows[1].FolderUID != "folder-c" || rows[1].SpaceUID != testRootID || rows[1].AnchorRel != "docs" {
		t.Fatalf("row[1] = %+v, want folder-c on %s with the docs anchor", rows[1], testRootID)
	}

	// 全停用:空集是诚实答案,不是错误。
	if err := f.svc.DisableTrash(t.Context(), "folder-a"); err != nil {
		t.Fatalf("DisableTrash: %v", err)
	}
	if err := f.svc.DisableTrash(t.Context(), "folder-c"); err != nil {
		t.Fatalf("DisableTrash: %v", err)
	}
	rows, err = f.svc.EnabledTrashPolicies(t.Context())
	if err != nil {
		t.Fatalf("EnabledTrashPolicies after disable: %v", err)
	}
	if len(rows) != 0 {
		t.Fatalf("rows = %+v, want empty after disabling every policy", rows)
	}
}
