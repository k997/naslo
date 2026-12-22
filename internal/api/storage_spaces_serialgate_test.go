package api

// create 族串行闸拒绝的传输透传钉测(naslo-dvd6):OPERATION_IN_PROGRESS
// 是域/装配面产出的 typed 码(域执行面的按设备串行闸),本面对它无任何
// 特殊化——409 + 信封码逐字透传,创建与冗余创建两端点同规。域闸语义
// (重叠键集互斥、幂等重放不误伤、恰好一次效应)在 internal/domain/
// storage/create_gate_test.go 钉死。

import (
	"net/http"
	"strings"
	"testing"

	"naslo/internal/errs"
)

func TestStorageSpacesCreateSerialGateRefusalPassesThrough(t *testing.T) {
	server, surface, client := newStorageSpacesTest(t)
	body := `{"name":"tank","deviceMajorMinor":"8:16","deviceRef":"/dev/disk/by-id/wwn-W-16",
		"expectedWwn":"W-16","expectedSizeBytes":1099511627776,
		"mountPoint":"/mnt/tank","fsType":"ext4"}`
	redundantBody := `{"name":"vault","layout":"MDADM_RAID1",
		"members":[{"deviceMajorMinor":"8:16","deviceRef":"/dev/disk/by-id/wwn-W-16"},
			{"deviceMajorMinor":"8:32","deviceRef":"/dev/disk/by-id/wwn-W-32"}],
		"mountPoint":"/mnt/vault","fsType":"ext4"}`
	surface.err = errs.E(errs.CodeOperationInProgress,
		"device 8:16 is already held by an in-flight create; concurrent destructive creates on overlapping device sets are refused and must be re-issued after the holder settles",
		"device", "8:16")

	// create-disk:409 + 信封码逐字。
	resp := storagePost(t, client, server.URL+"/api/v1/storage/spaces/create-disk", body)
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("create-disk status = %d, want 409 (OPERATION_IN_PROGRESS)", resp.StatusCode)
	}
	if got := storageSpacesReadAll(t, resp); !strings.Contains(got, `"code":"OPERATION_IN_PROGRESS"`) {
		t.Fatalf("create-disk envelope = %s, want the typed code verbatim", got)
	}

	// create-redundant:同规(跨链重叠成员集的并发拒绝同码)。
	resp = storagePost(t, client, server.URL+"/api/v1/storage/spaces/create-redundant", redundantBody)
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("create-redundant status = %d, want 409 (OPERATION_IN_PROGRESS)", resp.StatusCode)
	}
	if got := storageSpacesReadAll(t, resp); !strings.Contains(got, `"code":"OPERATION_IN_PROGRESS"`) {
		t.Fatalf("create-redundant envelope = %s, want the typed code verbatim", got)
	}
}
