package storage_test

// 冗余创建链的 storage.create 同事务审计发射钉测(naslo-2ea0 落缝、naslo-duik 换词;外测包,
// 动作词汇直钉 audit 域公开白名单常量)。发射点在链的首笔台账写
// (CreateSpace,域内 audit_tx.go):聚合+格式化收据事实进 details,
// actor=会话主体。单盘链/销毁链的同族钉测在包内 audit_tx_test.go。

import (
	"context"
	"strings"
	"testing"

	"naslo/internal/domain/audit"
	"naslo/internal/domain/storage"
	"naslo/internal/sqlite"
)

// TestRedundantCreateLandsStorageCreateAudit:mdadm 冗余链(与
// TestRedundantMDADMVerticalChain 同一产线真形 fabric)携带会话主体创建
// 成功后,audit_events 恰好一条 storage.create 行——actor=会话主体、
// target=新空间 UID、收据事实(backend/layout/fs_uuid/members)进 details。
func TestRedundantCreateLandsStorageCreateAudit(t *testing.T) {
	ctx := context.Background()
	mountPoint := t.TempDir()
	// 效应后观察的产线真形(与 MDADM 竖切钉测同一 fabric:成员盘
	// linux_raid_member,聚合器 md0 拼写 raid1 携带上层 FS 身份)。
	after := vtScan(storage.DeviceCoverageComplete, []storage.ObservedDevice{
		vtDisk("8:16", "sdb", "", "W-16", "S-16", "linux_raid_member", 500<<20),
		vtDisk("8:32", "sdc", "", "W-32", "S-32", "linux_raid_member", 400<<20),
		{MajorMinor: "9:0", Name: "md0", DeviceType: "raid1", ParentMajorMinor: "8:16",
			SizeBytes: 400 << 20, UUID: "fresh-fs", Fstype: "ext4"},
	}, nil, []string{"254:1"})
	creator, h := rdAssemble(t,
		[]*storage.CommittedScan{rdBlankScan(), after},
		storage.RedundantCreateReceipt{
			Backend: storage.BackendMDADM, Layout: storage.LayoutMDADMRAID1,
			BackendIdentity: "4da886f9:7b153b10:161612e9:d8c0f6eb",
			DeviceRef:       rdRefM,
			Members:         []string{rdRefA, rdRefB},
		},
		storage.FormatReceipt{DeviceRef: rdRefM, FSType: "ext4", FSUUID: "fresh-fs"},
		map[string]string{rdRefA: "8:16", rdRefB: "8:32", rdRefM: "9:0"},
		mountPoint, rdMountinfo(mountPoint, "9:0", "ext4"))

	out, err := creator.Create(ctx, storage.CreateRedundantSpaceRequest{
		Name:       "tank",
		Layout:     storage.LayoutMDADMRAID1,
		Members:    rdMembers(),
		MountPoint: mountPoint,
		FSType:     "ext4",
		Actor:      "usr-operator",
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}

	var n int
	var src, result string
	var actorAny any
	var target, details string
	if err := h.db.Read(ctx, func(q sqlite.Querier) error {
		return q.QueryRowContext(ctx,
			`SELECT count(*) FROM audit_events WHERE action = ?`, audit.ActionStorageCreate).Scan(&n)
	}); err != nil {
		t.Fatalf("count audit_events: %v", err)
	}
	if n != 1 {
		t.Fatalf("audit rows for storage.create = %d, want exactly 1", n)
	}
	if err := h.db.Read(ctx, func(q sqlite.Querier) error {
		return q.QueryRowContext(ctx,
			`SELECT source, actor_id, result, target, details_json FROM audit_events WHERE action = ?`,
			audit.ActionStorageCreate).Scan(&src, &actorAny, &result, &target, &details)
	}); err != nil {
		t.Fatalf("read audit row: %v", err)
	}
	if src != string(audit.SourceAPI) || result != string(audit.ResultOK) {
		t.Fatalf("audit source/result = %s/%s, want API/OK", src, result)
	}
	if actor, _ := actorAny.(string); actor != "usr-operator" {
		t.Fatalf("audit actor = %v, want session principal usr-operator", actorAny)
	}
	if target != out.Space.UID {
		t.Fatalf("audit target = %q, want created space %q", target, out.Space.UID)
	}
	for _, fact := range []string{"mdadm", "MDADM_RAID1", "fresh-fs", "4da886f9"} {
		if !containsSubstring(details, fact) {
			t.Fatalf("audit details = %q, want the aggregate receipt fact %q", details, fact)
		}
	}
}

func containsSubstring(haystack, needle string) bool {
	return strings.Contains(haystack, needle)
}
