package contentcore

// storageorchestrate_redundant_test.go — 冗余/聚合创建链的两进程竖切钉测
// (naslo-0o2m):create-redundant 链动词经真实 Core 域函数(RedundantSpace
// Creator.Create 整体在 Core)落真实 Core 库,聚合效应经布局分派面走
// Provider 效应面(zfs 池腿经 agg 腿通道),宿主腿对端是按 leg 契约说话的
// httptest 替身。钉面:
//   - 全链竖切:ZFS_MIRROR 链 200 → 台账行(space/binding/storage_zfs_
//     pool_records MOUNTED)+ storage.create 审计行(chain=redundant)只落
//     Core 库;zfs 池台账行是 boot 对账器的输入(naslo-rtam 缝的创建侧);
//   - 受控 cachefile:建池 argv 钉 <dataDir>/zfs/cachefile(rtam 同一常量
//     派生;池永不进宿主全局 import cache)+ canmount=noauto 数据集模板;
//   - 四拒腿闸:带签名成员的链 typed 拒绝,聚合效应零呼叫、台账零行;
//   - 形状门:畸形链请求体 typed SCHEMA_INVALID;
//   - 串行闸同源:创建/初始化/冗余三链共享同一 CreateSerialGate 实例
//     (nasd 装配同裁决,跨链重叠设备集互斥单点)。

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"naslo/internal/domain/storage"
	"naslo/internal/errs"
	"naslo/internal/providers/zfs"
	"naslo/internal/sqlite"
)

// redundantStubMembers 是替身世界的两块空白成员盘(boot 期身份与稳定引
// 用;四拒腿闸以 major:minor + 空白假定闭合)。
const (
	redMemberRef1 = "/dev/disk/by-id/ata-fake-8_16"
	redMemberRef2 = "/dev/disk/by-id/ata-fake-8_32"
	redMemberMM1  = "8:16"
	redMemberMM2  = "8:32"
	redPoolGUID   = "12345678901234567890"
)

// redundantStubManager 是冗余创建链的宿主腿对端替身:zfs 池腿的 agg 类按
// 观察到的世界作答(池缺席 → 建池 → GUID 在场;数据集 mounted 由
// zfs.mount.dataset 效应翻转),观察腿(扫描/引用解析/挂载表/stat/目录
// 内容)按阶段模型回答。记录 agg 呼叫序与建池/建数据集 argv 供钉测断言。
type redundantStubManager struct {
	t  *testing.T
	mu sync.Mutex

	stage         int  // 0 = 效应前世界(空白盘);1 = 效应后(成员带 zfs_member)
	created       bool // 建池效应已落地
	datasetName   string
	datasetMount  string
	mounted       bool
	aggCalls      []string
	createArgv    []string
	datasetArgv   []string
	invalidations int
}

func (s *redundantStubManager) preScan() *storage.CommittedScan {
	now := time.Now().UTC()
	rows := []storage.ObservedDevice{
		{MajorMinor: redMemberMM1, Name: "sdb", DeviceType: "disk", SizeBytes: 8_000_000_000},
		{MajorMinor: redMemberMM2, Name: "sdc", DeviceType: "disk", SizeBytes: 8_000_000_000},
	}
	judged := make([]storage.JudgedDevice, 0, len(rows))
	for _, d := range rows {
		judged = append(judged, storage.JudgedDevice{Device: d, Judgement: storage.DeviceEligible})
	}
	return &storage.CommittedScan{
		ScanID: "scan-pre", BootID: "boot-test", Coverage: storage.DeviceCoverageComplete,
		Producer: storage.DeviceScanProducer, StartedAt: now.Add(-time.Second), CollectedAt: now,
		CommittedAt: now, Judged: judged, Devices: rows,
	}
}

func (s *redundantStubManager) postScan() *storage.CommittedScan {
	now := time.Now().UTC().Add(time.Minute)
	rows := []storage.ObservedDevice{
		{MajorMinor: redMemberMM1, Name: "sdb", DeviceType: "disk", SizeBytes: 8_000_000_000, Fstype: storage.ZFSMemberFSType},
		{MajorMinor: redMemberMM2, Name: "sdc", DeviceType: "disk", SizeBytes: 8_000_000_000, Fstype: storage.ZFSMemberFSType},
	}
	judged := make([]storage.JudgedDevice, 0, len(rows))
	for _, d := range rows {
		judged = append(judged, storage.JudgedDevice{Device: d, Judgement: storage.DeviceInUse})
	}
	return &storage.CommittedScan{
		ScanID: "scan-post", BootID: "boot-test", Coverage: storage.DeviceCoverageComplete,
		Producer: storage.DeviceScanProducer, StartedAt: now.Add(-time.Second), CollectedAt: now,
		CommittedAt: now, Judged: judged, Devices: rows,
	}
}

func (s *redundantStubManager) handler() http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET /api/v1/service/storage-host/scan", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		var scan *storage.CommittedScan
		if s.stage == 0 {
			scan = s.preScan()
		} else {
			scan = s.postScan()
		}
		writeTestJSON(w, http.StatusOK, map[string]any{"scan": scan, "fresh": true})
	}))
	mux.Handle("POST /api/v1/service/storage-host/scan/invalidate", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		s.mu.Lock()
		s.stage = 1
		s.invalidations++
		s.mu.Unlock()
		writeTestJSON(w, http.StatusOK, map[string]time.Time{"watermark": time.Now().UTC()})
	}))
	mux.Handle("POST /api/v1/service/storage-host/resolve-ref", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Ref string `json:"ref"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		switch body.Ref {
		case redMemberRef1:
			writeTestJSON(w, http.StatusOK, map[string]any{"resolved": true, "majorMinor": redMemberMM1})
		case redMemberRef2:
			writeTestJSON(w, http.StatusOK, map[string]any{"resolved": true, "majorMinor": redMemberMM2})
		default:
			writeTestJSON(w, http.StatusOK, map[string]any{"resolved": false, "notExist": true, "detail": "stat: no such file"})
		}
	}))
	mux.Handle("POST /api/v1/service/storage-host/nested-mounts", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeTestJSON(w, http.StatusOK, map[string]any{"nested": []string{}})
	}))
	mux.Handle("POST /api/v1/service/storage-host/agg/call", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Class string   `json:"class"`
			Argv  []string `json:"argv"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			s.t.Fatalf("decode agg call: %v", err)
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		s.aggCalls = append(s.aggCalls, body.Class)
		switch body.Class {
		case zfs.ClassPoolGet:
			if s.created {
				writeTestJSON(w, http.StatusOK, map[string]any{"result": map[string]any{
					"exitCode": 0, "stdout": redPoolGUID + "\n"}})
				return
			}
			writeTestJSON(w, http.StatusOK, map[string]any{"result": map[string]any{
				"exitCode": 1, "stdout": "", "stderr": "cannot open 'nsl-test': no such pool\n"}})
		case zfs.ClassPoolCreate:
			s.createArgv = append([]string(nil), body.Argv...)
			// 建池 argv 词形(zpoolCreateLayoutArgs 镜像):组词在池名后,
			// 成员收尾;效应落地,后续身份读转到在场世界。
			if len(s.createArgv) < 16 || s.createArgv[0] != "create" || s.createArgv[14] != "mirror" {
				s.t.Fatalf("pool create argv = %v, want [create -o… <name> mirror <members…>]", s.createArgv)
			}
			s.created = true
			writeTestJSON(w, http.StatusOK, map[string]any{"result": map[string]any{"exitCode": 0}})
		case zfs.ClassDatasetCreate:
			s.datasetArgv = append([]string(nil), body.Argv...)
			if len(s.datasetArgv) < 3 || s.datasetArgv[0] != "create" {
				s.t.Fatalf("dataset create argv = %v, want [create -o canmount=noauto … <name>]", s.datasetArgv)
			}
			s.datasetName = s.datasetArgv[len(s.datasetArgv)-1]
			for i, arg := range s.datasetArgv {
				if arg == "-o" && i+1 < len(s.datasetArgv) && strings.HasPrefix(s.datasetArgv[i+1], "mountpoint=") {
					s.datasetMount = strings.TrimPrefix(s.datasetArgv[i+1], "mountpoint=")
				}
			}
			writeTestJSON(w, http.StatusOK, map[string]any{"result": map[string]any{"exitCode": 0}})
		case zfs.ClassDatasetGet:
			if len(body.Argv) != 7 {
				s.t.Fatalf("dataset get argv = %v, want 7 fields", body.Argv)
			}
			switch body.Argv[5] {
			case "canmount":
				writeTestJSON(w, http.StatusOK, map[string]any{"result": map[string]any{
					"exitCode": 0, "stdout": "noauto\n"}})
			case "mountpoint":
				writeTestJSON(w, http.StatusOK, map[string]any{"result": map[string]any{
					"exitCode": 0, "stdout": s.datasetMount + "\n"}})
			case "mounted":
				mounted := "no"
				if s.mounted {
					mounted = "yes"
				}
				writeTestJSON(w, http.StatusOK, map[string]any{"result": map[string]any{
					"exitCode": 0, "stdout": mounted + "\n"}})
			default:
				s.t.Fatalf("unexpected dataset property %q", body.Argv[5])
			}
		case zfs.ClassDatasetMount:
			if len(body.Argv) != 2 || body.Argv[0] != "mount" || body.Argv[1] != s.datasetName {
				s.t.Fatalf("dataset mount argv = %v, want [mount %s]", body.Argv, s.datasetName)
			}
			s.mounted = true // 效应落地,世界变更
			writeTestJSON(w, http.StatusOK, map[string]any{"result": map[string]any{"exitCode": 0}})
		default:
			s.t.Fatalf("unexpected agg class %q", body.Class)
		}
	}))
	mux.Handle("GET /api/v1/service/storage-host/mount/table", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		s.mu.Lock()
		mounted, dataset, datasetMount := s.mounted, s.datasetName, s.datasetMount
		s.mu.Unlock()
		table := "22 1 254:2 / / rw - ext4 /dev/root rw\n"
		if mounted {
			table += "24 1 0:80 / " + datasetMount + " rw - zfs " + dataset + " rw\n"
		}
		writeTestJSON(w, http.StatusOK, map[string]string{"table": table})
	}))
	mux.Handle("POST /api/v1/service/storage-host/stat", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Path   string `json:"path"`
			Follow bool   `json:"follow"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		s.mu.Lock()
		mounted := s.mounted
		s.mu.Unlock()
		if !body.Follow && !mounted {
			// S8 目标探针(lstat):挂载前目标缺席——zfs mount 创建之,
			// 零遮蔽(zfsBootStubManager 同款世界模型)。
			writeTestJSON(w, http.StatusOK, map[string]any{"ok": false, "notExist": true, "detail": "stat: no such file"})
			return
		}
		writeTestJSON(w, http.StatusOK, map[string]any{"ok": true,
			"mode": fakeStatDir, "size": int64(0), "rdev": 0, "isDir": true})
	}))
	mux.Handle("POST /api/v1/service/storage-host/dir-entries", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeTestJSON(w, http.StatusOK, map[string]any{"ok": true, "entries": []string{}})
	}))
	return mux
}

// zfsBootMountValue 是 dataset create argv 遍历的占位帮助(保持循环形状
// 可读;挂载点实际在下方第二遍循环里抓取)。
func zfsBootMountValue(dst *string, i int, arg string) string { return "\x00never-matches" }

// datasetMountPointFor 是挂载表替身的数据集挂载点(替身世界的挂载点与
// 建数据集 argv 的 mountpoint 同值——观察词形就是链路的证据)。
func datasetMountPointFor(dataset string) string {
	return "/srv/spaces/" + dataset + "-mp"
}

// TestChainCreateRedundantZFSMirrorEndToEnd 钉全链竖切:create-redundant
// 链动词 200 → 台账三行 + zfs 池记录行(MOUNTED)+ storage.create 审计行
// 只落 Core 库;建池 argv 钉受控 cachefile(数据目录派生)与 mirror 组词,
// 建数据集 argv 钉 canmount=noauto 模板与受控挂载点;效应依序恰好一次。
func TestChainCreateRedundantZFSMirrorEndToEnd(t *testing.T) {
	stub := &redundantStubManager{t: t}
	host := httptest.NewServer(stub.handler())
	defer host.Close()
	wiring, err := ManagerProxyFromFlags(host.URL, serviceToken)
	if err != nil {
		t.Fatalf("manager wiring: %v", err)
	}
	dataDir := t.TempDir()
	asm, err := buildForTest(t, AssemblyConfig{DataDir: dataDir, Version: "test-core", Manager: wiring})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	t.Cleanup(func() { _ = asm.Close() })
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
		SpaceUID        string   `json:"spaceUid"`
		Management      string   `json:"management"`
		BindingUID      string   `json:"bindingUid"`
		FsUUID          string   `json:"fsUuid"`
		MountUID        string   `json:"mountUid"`
		MountState      string   `json:"mountState"`
		MountPoint      string   `json:"mountPoint"`
		FstabBackupPath string   `json:"fstabBackupPath"`
		Backend         string   `json:"backend"`
		Layout          string   `json:"layout"`
		BackendIdentity string   `json:"backendIdentity"`
		DeviceRef       string   `json:"deviceRef"`
		Members         []string `json:"members"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &view); err != nil {
		t.Fatalf("decode outcome: %v", err)
	}
	if view.SpaceUID == "" || view.Management != "Managed" || view.Backend != "zfs" || view.Layout != "ZFS_MIRROR" ||
		view.MountState != "MOUNTED" || view.BackendIdentity != redPoolGUID || view.FsUUID != redPoolGUID {
		t.Fatalf("outcome = %+v", view)
	}
	// zfs 池腿的投影词形:数据集寻址词、绑定身份与池 GUID 同源、fstab
	// 语义空缺如实空串(zfs 不走 fstab,naslo-bene 放行)。
	if !strings.HasPrefix(view.DeviceRef, "nsl-") || !strings.HasSuffix(view.DeviceRef, "/data") ||
		view.DeviceRef != view.DeviceRef[:len("nsl-")+16]+"/data" {
		t.Fatalf("deviceRef = %q, want the minted nsl-16hex/data word form", view.DeviceRef)
	}
	if view.FstabBackupPath != "" {
		t.Fatalf("fstabBackupPath = %q, want the honest empty string (zfs never enters fstab)", view.FstabBackupPath)
	}
	if len(view.Members) != 2 || view.Members[0] != redMemberRef1 || view.Members[1] != redMemberRef2 {
		t.Fatalf("receipt members = %v, want the verbatim request member echo", view.Members)
	}

	// 建池 argv:受控 cachefile 钉在 Core 数据目录派生落点(rtam 常量;
	// 池永不进宿主全局 import cache),成员以稳定引用收尾。
	stub.mu.Lock()
	createArgv := append([]string(nil), stub.createArgv...)
	datasetArgv := append([]string(nil), stub.datasetArgv...)
	aggCalls := append([]string(nil), stub.aggCalls...)
	stub.mu.Unlock()
	cachefile := dataDir + "/zfs/cachefile"
	pinned := false
	for _, arg := range createArgv {
		if arg == "cachefile="+cachefile {
			pinned = true
		}
	}
	if !pinned {
		t.Fatalf("pool create argv %v does not pin the controlled cachefile %s", createArgv, cachefile)
	}
	if createArgv[len(createArgv)-2] != redMemberRef1 || createArgv[len(createArgv)-1] != redMemberRef2 {
		t.Fatalf("pool create argv %v does not carry the member refs verbatim", createArgv)
	}
	// 建数据集 argv:canmount=noauto 模板 + 受控挂载点(boot 对账恢复动词
	// 的前提;客户端选项词形级拒绝在域面)。
	noauto := false
	for i, arg := range datasetArgv {
		if arg == "-o" && i+1 < len(datasetArgv) && datasetArgv[i+1] == "canmount=noauto" {
			noauto = true
		}
		if arg == "-o" && i+1 < len(datasetArgv) && datasetArgv[i+1] == "mountpoint=/srv/spaces/tank" {
			noauto = true
		}
	}
	if !noauto {
		t.Fatalf("dataset create argv %v does not carry the noauto template and the controlled mountpoint", datasetArgv)
	}
	// 效应依序恰好一次:缺席探 → 建池 → GUID 读回 → 建数据集 → fence 读
	// (结算:)挂载点读 → 显式挂载 → mounted 读回。建池恰好一次。
	createCount := 0
	for _, c := range aggCalls {
		if c == zfs.ClassPoolCreate {
			createCount++
		}
	}
	if createCount != 1 {
		t.Fatalf("pool create dispatched %d times, want exactly 1 (agg calls %v)", createCount, aggCalls)
	}

	// 台账行只落 Core 库:空间行、绑定行(provider=zfs,fs_uuid=池 GUID)、
	// zfs 池记录行(MOUNTED——boot 对账器的输入)、storage.create 审计行。
	ctx := context.Background()
	var count int
	if err := asm.db.Read(ctx, func(q sqlite.Querier) error {
		return q.QueryRowContext(ctx,
			"SELECT COUNT(*) FROM storage_spaces WHERE id = ? AND management = 'Managed'", view.SpaceUID).Scan(&count)
	}); err != nil || count != 1 {
		t.Fatalf("space row: count %d err %v", count, err)
	}
	if err := asm.db.Read(ctx, func(q sqlite.Querier) error {
		return q.QueryRowContext(ctx,
			"SELECT COUNT(*) FROM space_bindings WHERE space_id = ? AND provider = 'zfs' AND fs_uuid = ?",
			view.SpaceUID, redPoolGUID).Scan(&count)
	}); err != nil || count != 1 {
		t.Fatalf("binding row: count %d err %v", count, err)
	}
	if err := asm.db.Read(ctx, func(q sqlite.Querier) error {
		return q.QueryRowContext(ctx,
			"SELECT COUNT(*) FROM storage_zfs_pool_records WHERE space_uid = ? AND state = 'MOUNTED' AND pool_guid = ?",
			view.SpaceUID, redPoolGUID).Scan(&count)
	}); err != nil || count != 1 {
		t.Fatalf("zfs pool record row: count %d err %v (the v070 ledger row is the boot reconciler's input)", count, err)
	}
	if err := asm.db.Read(ctx, func(q sqlite.Querier) error {
		return q.QueryRowContext(ctx,
			"SELECT COUNT(*) FROM audit_events WHERE source = 'API' AND actor_id = 'usr-admin123' AND action = 'storage.create' AND details_json LIKE '%redundant%'",
		).Scan(&count)
	}); err != nil || count != 1 {
		t.Fatalf("audit row: count %d err %v", count, err)
	}
}

// TestChainCreateRedundantGateRefusalZeroLedger 钉四拒腿闸:成员盘带签名
// 的链 typed 拒绝,聚合效应零呼叫、台账零行(拒绝即零效应零写)。
func TestChainCreateRedundantGateRefusalZeroLedger(t *testing.T) {
	stub := &redundantStubManager{t: t}
	stub.mu.Lock()
	stub.stage = 1 // 效应前世界就带 zfs_member 签名:空白盘闸在效应前拒
	stub.mu.Unlock()
	host := httptest.NewServer(stub.handler())
	defer host.Close()
	wiring, err := ManagerProxyFromFlags(host.URL, serviceToken)
	if err != nil {
		t.Fatalf("manager wiring: %v", err)
	}
	asm, err := buildForTest(t, AssemblyConfig{DataDir: t.TempDir(), Version: "test-core", Manager: wiring})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	t.Cleanup(func() { _ = asm.Close() })
	h := asm.Handler

	rec := doService(t, h, http.MethodPost, "/api/v1/service/storage/chains/create-redundant",
		`{"actor":"usr-admin123","request":{"name":"tank","layout":"ZFS_MIRROR","members":[
			{"deviceMajorMinor":"8:16","deviceRef":"`+redMemberRef1+`"},
			{"deviceMajorMinor":"8:32","deviceRef":"`+redMemberRef2+`"}],
			"mountPoint":"/srv/spaces/tank"}}`,
		serviceToken)
	if rec.Code == http.StatusOK || rec.Code == http.StatusInternalServerError {
		t.Fatalf("signed member must be refused by the blank-disk gate: status %d body %s", rec.Code, rec.Body.String())
	}
	stub.mu.Lock()
	calls := len(stub.aggCalls)
	stub.mu.Unlock()
	if calls != 0 {
		t.Fatalf("agg channel called %d times; the member gate refusal must precede any effect", calls)
	}
	assertZeroLedgerRows(t, asm)
	var count int
	if err := asm.db.Read(context.Background(), func(q sqlite.Querier) error {
		return q.QueryRowContext(context.Background(),
			"SELECT COUNT(*) FROM storage_zfs_pool_records").Scan(&count)
	}); err != nil || count != 0 {
		t.Fatalf("zfs pool records: count %d err %v", count, err)
	}
}

// TestChainCreateRedundantMalformedBodyTypedRefusal 钉形状门:畸形链请求
// 体 typed SCHEMA_INVALID,零效应零台账。
func TestChainCreateRedundantMalformedBodyTypedRefusal(t *testing.T) {
	stub := &redundantStubManager{t: t}
	host := httptest.NewServer(stub.handler())
	defer host.Close()
	wiring, err := ManagerProxyFromFlags(host.URL, serviceToken)
	if err != nil {
		t.Fatalf("manager wiring: %v", err)
	}
	asm, err := buildForTest(t, AssemblyConfig{DataDir: t.TempDir(), Version: "test-core", Manager: wiring})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	t.Cleanup(func() { _ = asm.Close() })
	h := asm.Handler
	rec := doService(t, h, http.MethodPost, "/api/v1/service/storage/chains/create-redundant",
		`{"actor":"usr-admin123","request":{"name":"tank","unknown_field":1}}`, serviceToken)
	requireServiceCode(t, rec, http.StatusUnprocessableEntity, errs.CodeSchemaInvalid)
	stub.mu.Lock()
	calls := len(stub.aggCalls)
	stub.mu.Unlock()
	if calls != 0 {
		t.Fatalf("agg channel called %d times on a malformed body", calls)
	}
	assertZeroLedgerRows(t, asm)
}

// TestStorageCreateFamilySharesSerialGate 钉串行闸同源(nasd 装配同裁决):
// 单盘/初始化/冗余三链共享同一 CreateSerialGate 实例——跨链重叠设备集
// 互斥单点在 Core。
func TestStorageCreateFamilySharesSerialGate(t *testing.T) {
	stub := &redundantStubManager{t: t}
	host := httptest.NewServer(stub.handler())
	defer host.Close()
	wiring, err := ManagerProxyFromFlags(host.URL, serviceToken)
	if err != nil {
		t.Fatalf("manager wiring: %v", err)
	}
	asm, err := buildForTest(t, AssemblyConfig{DataDir: t.TempDir(), Version: "test-core", Manager: wiring})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	t.Cleanup(func() { _ = asm.Close() })
	chains, err := newStorageOrchestrators(asm.db, wiring, t.TempDir())
	if err != nil {
		t.Fatalf("newStorageOrchestrators: %v", err)
	}
	gate := chains.creator.SerialGate()
	if gate == nil || gate != chains.initializer.SerialGate() || gate != chains.redundant.SerialGate() ||
		gate != chains.destroyer.SerialGate() || gate != chains.zfsDestroyer.SerialGate() {
		t.Fatal("the create and destroy families must share one serial gate instance (cross-chain overlap mutex)")
	}
}
