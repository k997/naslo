package contentcore

// storageorchestrate_destroy_test.go — 销毁族链动词的两进程竖切钉测
// (naslo-zq3u):destroy-precheck/destroy-plan/destroy 经真实 Core 域函数
// (DestroyPrechecker/SpaceDestroyer 与 zfs 半边,按绑定 Provider 分派)落
// 真实 Core 库,宿主腿对端是按 leg 契约说话的 httptest 替身。钉面:
//   - 全链竖切:创建链落格的空白世界 → 预检 VERIFIED → 预览决策锚 →
//     确认门 428(零效应)→ 锚失配 409 → 确认放行:卸载腿(mount.remove
//     + fstab.remove)→ 擦除腿(证据前置,恰好一次)→ 写后必观察 →
//     台账结算(External + 绑定行删除 + 尝试行 SETTLED + storage.destroy
//     审计行)——链序依字钉死;
//   - 分派钉:zfs 绑定词形路由 ZFSSpaceDestroyer(确认门 428 词形是 zfs
//     池词,不是块设备词——路由不吞词形);
//   - 形状门:畸形链请求体 typed SCHEMA_INVALID。

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"naslo/internal/errs"
	"naslo/internal/sqlite"
)

// destroySpaceViaChain 经创建链落一个 Managed 空间(空白盘 8:16 → ext4
// fs-new-1,挂载 APPLIED——销毁链的前置世界),返回空间 UID。
func destroySpaceViaChain(t *testing.T, h http.Handler) string {
	t.Helper()
	rec := doService(t, h, http.MethodPost, "/api/v1/service/storage/chains/create-disk",
		`{"actor":"usr-admin123","request":{"name":"tank","deviceMajorMinor":"8:16","deviceRef":"/dev/disk/by-id/ata-fake-8_16","mountPoint":"/srv/spaces/tank","fsType":"ext4"}}`,
		serviceToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("create-disk chain: status %d body %s", rec.Code, rec.Body.String())
	}
	var view struct {
		SpaceUID string `json:"spaceUid"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &view); err != nil || view.SpaceUID == "" {
		t.Fatalf("decode create outcome %q: %v", rec.Body.String(), err)
	}
	return view.SpaceUID
}

// TestChainDestroyVerticalEndToEnd 钉销毁链全链竖切:预检/预览零写入、
// 确认门 428 零效应、锚失配 409 零效应、放行链依「卸载→擦除→写后必观察
// →台账结算」依序恰好一次,台账收口诚实。
func TestChainDestroyVerticalEndToEnd(t *testing.T) {
	stub := newStubHostManager(t)
	host := httptest.NewServer(stub.handler())
	defer host.Close()
	asm := assembleCoreWithManager(t, host.URL)
	h := asm.Handler
	spaceUID := destroySpaceViaChain(t, h)

	// 预检:零效应,事实 VERIFIED(块设备链投影 IdentityVerdict 词)。
	recPre := doService(t, h, http.MethodPost, "/api/v1/service/storage/chains/destroy-precheck",
		`{"actor":"","request":{"spaceUid":"`+spaceUID+`"}}`, serviceToken)
	if recPre.Code != http.StatusOK {
		t.Fatalf("destroy-precheck chain: status %d body %s", recPre.Code, recPre.Body.String())
	}
	var pre struct {
		SpaceUID         string `json:"spaceUid"`
		DeviceMajorMinor string `json:"deviceMajorMinor"`
		FsUUID           string `json:"fsUuid"`
		Identity         string `json:"identity"`
	}
	if err := json.Unmarshal(recPre.Body.Bytes(), &pre); err != nil {
		t.Fatalf("decode precheck: %v", err)
	}
	if pre.SpaceUID != spaceUID || pre.DeviceMajorMinor != "8:16" || pre.FsUUID != "fs-new-1" ||
		pre.Identity != "VERIFIED" {
		t.Fatalf("precheck = %+v", pre)
	}

	// 预览:零写入,决策锚在场(确认对话的决策基座)。
	recPlan := doService(t, h, http.MethodPost, "/api/v1/service/storage/chains/destroy-plan",
		`{"actor":"","request":{"spaceUid":"`+spaceUID+`"}}`, serviceToken)
	if recPlan.Code != http.StatusOK {
		t.Fatalf("destroy-plan chain: status %d body %s", recPlan.Code, recPlan.Body.String())
	}
	var plan struct {
		Anchor  string `json:"anchor"`
		Members []struct {
			DeviceMajorMinor string `json:"deviceMajorMinor"`
		} `json:"members"`
	}
	if err := json.Unmarshal(recPlan.Body.Bytes(), &plan); err != nil || plan.Anchor == "" {
		t.Fatalf("decode plan %q: %v", recPlan.Body.String(), err)
	}
	if len(plan.Members) != 1 || plan.Members[0].DeviceMajorMinor != "8:16" {
		t.Fatalf("plan members = %+v, want the single member 8:16", plan.Members)
	}

	// 确认门:confirm 缺席 → typed 428 零效应(销毁是最高危动词)。
	recNoConfirm := doService(t, h, http.MethodPost, "/api/v1/service/storage/chains/destroy",
		`{"actor":"usr-admin123","request":{"spaceUid":"`+spaceUID+`","anchor":"`+plan.Anchor+`"}}`, serviceToken)
	requireServiceCode(t, recNoConfirm, http.StatusPreconditionRequired, errs.CodePreconditionRequired)
	stub.mu.Lock()
	if stub.wipeCalls != 0 || !stub.mounted {
		t.Fatalf("the 428 refusal must be zero-effect (wipeCalls %d mounted %v)", stub.wipeCalls, stub.mounted)
	}
	stub.mu.Unlock()

	// 锚失配:预览后世界漂移词形 → typed 409 零效应。
	recStale := doService(t, h, http.MethodPost, "/api/v1/service/storage/chains/destroy",
		`{"actor":"usr-admin123","request":{"spaceUid":"`+spaceUID+`","anchor":"stale-anchor","confirm":true}}`, serviceToken)
	requireServiceCode(t, recStale, http.StatusConflict, errs.CodeVersionConflict)
	stub.mu.Lock()
	if stub.wipeCalls != 0 {
		t.Fatalf("the 409 refusal must be zero-effect (wipeCalls %d)", stub.wipeCalls)
	}
	stub.mu.Unlock()

	// 放行:锚+确认 → 链序依字(卸载腿先于擦除腿;擦除恰好一次),应答
	// 是重读台账行 + 收据。
	recOK := doService(t, h, http.MethodPost, "/api/v1/service/storage/chains/destroy",
		`{"actor":"usr-admin123","request":{"spaceUid":"`+spaceUID+`","anchor":"`+plan.Anchor+`","confirm":true}}`, serviceToken)
	if recOK.Code != http.StatusOK {
		t.Fatalf("destroy chain: status %d body %s", recOK.Code, recOK.Body.String())
	}
	var out struct {
		SpaceUID       string `json:"spaceUid"`
		Management     string `json:"management"`
		DeviceRef      string `json:"deviceRef"`
		Cleared        bool   `json:"cleared"`
		ClearedFsUUID  string `json:"clearedFsUuid"`
		MemberReceipts []struct {
			DeviceRef        string `json:"deviceRef"`
			Cleared          bool   `json:"cleared"`
			DeviceMajorMinor string `json:"deviceMajorMinor"`
		} `json:"memberReceipts"`
	}
	if err := json.Unmarshal(recOK.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode destroy outcome: %v", err)
	}
	if out.SpaceUID != spaceUID || out.Management != "External" || !out.Cleared ||
		out.ClearedFsUUID != "fs-new-1" || out.DeviceRef != "/dev/block/8:16" {
		t.Fatalf("destroy outcome = %+v", out)
	}
	if len(out.MemberReceipts) != 1 || out.MemberReceipts[0].DeviceMajorMinor != "8:16" || !out.MemberReceipts[0].Cleared {
		t.Fatalf("member receipts = %+v", out.MemberReceipts)
	}

	// 链序钉:卸载腿(mount.remove + fstab.remove)先于擦除;擦除恰好一次。
	stub.mu.Lock()
	log := append([]string(nil), stub.effectLog...)
	wipeCalls := stub.wipeCalls
	wipes := append([]map[string]any(nil), stub.wipePayload...)
	stub.mu.Unlock()
	if wipeCalls != 1 {
		t.Fatalf("wipe dispatched %d times, want exactly 1 (effect log %v)", wipeCalls, log)
	}
	umountIdx, fstabRemoveIdx, wipeIdx := -1, -1, -1
	for i, entry := range log {
		switch entry {
		case "mount:mount.remove":
			umountIdx = i
		case "mount:fstab.remove":
			fstabRemoveIdx = i
		case "wipe":
			wipeIdx = i
		}
	}
	if umountIdx == -1 || wipeIdx == -1 || umountIdx > wipeIdx || fstabRemoveIdx == -1 || fstabRemoveIdx > wipeIdx {
		t.Fatalf("effect log %v: the detach legs (umount/fstab.remove) must precede the wipe", log)
	}
	if wipes[0]["fsUuid"] != "fs-new-1" || wipes[0]["majorMinor"] != "8:16" {
		t.Fatalf("wipe evidence = %v, want the precheck-observed fs identity pinned", wipes[0])
	}

	// 台账收口:空间 External、绑定行删除、挂载记录退役、尝试行结算、
	// storage.destroy 审计行(主体=链转发的 actor)。
	ctx := context.Background()
	var count int
	if err := asm.db.Read(ctx, func(q sqlite.Querier) error {
		return q.QueryRowContext(ctx,
			"SELECT COUNT(*) FROM storage_spaces WHERE id = ? AND management = 'External'", spaceUID).Scan(&count)
	}); err != nil || count != 1 {
		t.Fatalf("space row: count %d err %v", count, err)
	}
	if err := asm.db.Read(ctx, func(q sqlite.Querier) error {
		return q.QueryRowContext(ctx,
			"SELECT COUNT(*) FROM space_bindings WHERE space_id = ?", spaceUID).Scan(&count)
	}); err != nil || count != 0 {
		t.Fatalf("binding row must be gone: count %d err %v", count, err)
	}
	if err := asm.db.Read(ctx, func(q sqlite.Querier) error {
		return q.QueryRowContext(ctx,
			"SELECT COUNT(*) FROM mount_records WHERE space_id = ? AND state = 'REMOVED'", spaceUID).Scan(&count)
	}); err != nil || count != 1 {
		t.Fatalf("mount record: count %d err %v", count, err)
	}
	if err := asm.db.Read(ctx, func(q sqlite.Querier) error {
		return q.QueryRowContext(ctx,
			"SELECT COUNT(*) FROM storage_destroy_attempts WHERE space_uid = ? AND state = 'SETTLED'", spaceUID).Scan(&count)
	}); err != nil || count != 1 {
		t.Fatalf("destroy attempt row: count %d err %v (durable authorization settles with the ledger)", count, err)
	}
	if err := asm.db.Read(ctx, func(q sqlite.Querier) error {
		return q.QueryRowContext(ctx,
			"SELECT COUNT(*) FROM audit_events WHERE actor_id = 'usr-admin123' AND action = 'storage.destroy'").Scan(&count)
	}); err != nil || count != 1 {
		t.Fatalf("audit row: count %d err %v", count, err)
	}
}

// TestChainDestroyZFSSpaceDispatchesToZFSDestroyer 钉分派词形:zfs 绑定词
// 形路由 ZFSSpaceDestroyer——确认门 428 的拒绝词是 zfs 池词(块设备链的
// 428 词不同),路由不吞词形。
func TestChainDestroyZFSSpaceDispatchesToZFSDestroyer(t *testing.T) {
	stub := &redundantStubManager{t: t}
	host := httptest.NewServer(stub.handler())
	defer host.Close()
	asm := assembleCoreWithManager(t, host.URL)
	h := asm.Handler

	rec := doService(t, h, http.MethodPost, "/api/v1/service/storage/chains/create-redundant",
		`{"actor":"usr-admin123","request":{"name":"tank","layout":"ZFS_MIRROR","members":[
			{"deviceMajorMinor":"8:16","deviceRef":"`+redMemberRef1+`"},
			{"deviceMajorMinor":"8:32","deviceRef":"`+redMemberRef2+`"}],
			"mountPoint":"/srv/spaces/tank"}}`,
		serviceToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("create-redundant chain: status %d body %s", rec.Code, rec.Body.String())
	}
	var view struct {
		SpaceUID string `json:"spaceUid"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &view); err != nil || view.SpaceUID == "" {
		t.Fatalf("decode create outcome %q: %v", rec.Body.String(), err)
	}

	// 确认门:zfs 半边的 428 词形("zfs destroy clears the pool and every
	// member signature")——块设备链在此词形不同,词到即分派已中。
	recRefuse := doService(t, h, http.MethodPost, "/api/v1/service/storage/chains/destroy",
		`{"actor":"usr-admin123","request":{"spaceUid":"`+view.SpaceUID+`","anchor":"whatever"}}`, serviceToken)
	requireServiceCode(t, recRefuse, http.StatusPreconditionRequired, errs.CodePreconditionRequired)
	if !strings.Contains(recRefuse.Body.String(), "zfs destroy clears the pool") {
		t.Fatalf("zfs space destroy 428 body %s does not carry the zfs-chain word; the dispatch routed to the wrong destroyer", recRefuse.Body.String())
	}
	stub.mu.Lock()
	calls := len(stub.aggCalls)
	stub.mu.Unlock()
	if calls == 0 {
		t.Fatal("the create chain must have reached the agg channel")
	}
}

// TestChainDestroyMalformedBodyTypedRefusal 钉形状门:畸形销毁族链请求体
// typed SCHEMA_INVALID,零效应。
func TestChainDestroyMalformedBodyTypedRefusal(t *testing.T) {
	stub := newStubHostManager(t)
	host := httptest.NewServer(stub.handler())
	defer host.Close()
	asm := assembleCoreWithManager(t, host.URL)
	h := asm.Handler
	for _, path := range []string{
		"/api/v1/service/storage/chains/destroy-precheck",
		"/api/v1/service/storage/chains/destroy-plan",
		"/api/v1/service/storage/chains/destroy",
	} {
		rec := doService(t, h, http.MethodPost, path,
			`{"actor":"usr-admin123","request":{"unknown_field":1}}`, serviceToken)
		requireServiceCode(t, rec, http.StatusUnprocessableEntity, errs.CodeSchemaInvalid)
	}
	stub.mu.Lock()
	wipes := stub.wipeCalls
	stub.mu.Unlock()
	if wipes != 0 {
		t.Fatalf("wipe dispatched %d times on malformed bodies", wipes)
	}
	assertZeroLedgerRows(t, asm)
}
