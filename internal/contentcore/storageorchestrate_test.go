package contentcore

// storageorchestrate_test.go — 跨进程编排缝的竖切钉测(naslo-ca0d):链动
// 词经真实 Core 域函数落真实 Core 库,宿主腿对端是按 leg 契约说话的
// httptest 替身(Manager 侧同词形的生产行为由 managercore 的
// storagehost.go 与 face_storage_test.go 独立钉死——两侧独立钉同一契约,
// 缝即词形)。
//
// 钉面:
//   - 全链竖切:创建链/初始化链 200 → 台账行(space/binding/mount APPLIED)
//     只落 Core 库,应答是重读台账行的 api 视图;
//   - 四拒腿闸:带签名的目标 typed 拒绝,零台账零效应;
//   - 效应 UNCERTAIN:格式化腿答结果不明 → 链零结算零台账;
//   - 退休 poison:invalidate 不可证实 → 后续观察拒绝(SERVER_BUSY),
//     链拒绝零台账(绝不在未证实退休的世界上盲继续);
//   - 形状门:畸形链请求体 typed SCHEMA_INVALID。

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"naslo/internal/domain/storage"
	"naslo/internal/errs"
	"naslo/internal/sqlite"
)

// requireServiceCode 是本文件的 typed 应答断言(与 requireCoreCode 同形,
// 就地声明保持钉测自包含)。
func requireServiceCode(t *testing.T, rec *httptest.ResponseRecorder, status int, code errs.Code) {
	t.Helper()
	if rec.Code != status {
		t.Fatalf("status = %d, want %d (body %s)", rec.Code, status, rec.Body.String())
	}
	var env struct {
		Error errs.Body `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode error envelope %q: %v", rec.Body.String(), err)
	}
	if env.Error.Code != code {
		t.Fatalf("error code = %q, want %q (body %s)", env.Error.Code, code, rec.Body.String())
	}
}

// stubHostManager 是宿主腿对端的替身:按阶段回答观察腿,记录效应腿呼叫。
// 阶段模型(stage 0 = 效应前世界;invalidate 之后 = 效应后世界)镜像域链
// 的水位线语义。
type stubHostManager struct {
	t  *testing.T
	mu sync.Mutex

	stage        int  // 0 = 效应前;1 = 格式化后(目标盘带新 fs 签名)
	invalidateOK bool // false = invalidate 恒失败(poison 钉测)
	mounted      bool // mount.add 之后的挂载表世界
	formatCalls  int
	effectLog    []string // 依序记录效应腿呼叫(action 或腿名)

	// wipedWorld 是擦除效应后的世界(naslo-zq3u 销毁链竖切):签名缺席
	// 的空白盘,与 stage 解耦(invalidate 不再翻转它——效应后的世界
	// 不因后续退休腿回到效应前)。
	wipedWorld  bool
	wipeCalls   int
	wipePayload []map[string]any

	// partitionRef 是 mkpart 收据携带的分区节点(mkpart 后 resolve-ref
	// 对 by-partlabel 引用答它)。
	partitionMajorMinor string
	partitionNode       string

	// ensurePayloads 是 mountpoint.ensure 呼叫的 payload 依序记录(naslo-
	// bt4m:链内挂载点目录/属主建立的建立腿,属主 id 对来自 Core 运行身份)。
	ensurePayloads []map[string]any
}

func newStubHostManager(t *testing.T) *stubHostManager {
	return &stubHostManager{t: t, invalidateOK: true,
		partitionMajorMinor: "8:17", partitionNode: "/dev/sdb1"}
}

// preScanDoc 是效应前世界:COMPLETE 观察下的空白 ELIGIBLE 盘 8:16
// (无签名、无挂载、非系统盘——四拒腿闸对空白盘放行)。
func (s *stubHostManager) preScan() *storage.CommittedScan {
	now := time.Now().UTC()
	return &storage.CommittedScan{
		ScanID: "scan-pre", BootID: "boot-test", Coverage: storage.DeviceCoverageComplete,
		Producer: storage.DeviceScanProducer, StartedAt: now.Add(-time.Second), CollectedAt: now,
		CommittedAt: now,
		Judged: []storage.JudgedDevice{{
			Device:    storage.ObservedDevice{MajorMinor: "8:16", Name: "sdb", DeviceType: "disk", SizeBytes: 8_000_000_000},
			Judgement: storage.DeviceEligible,
		}},
		Devices: []storage.ObservedDevice{
			{MajorMinor: "8:16", Name: "sdb", DeviceType: "disk", SizeBytes: 8_000_000_000},
		},
	}
}

// postScanDoc 是格式化效应后的世界:同一盘携带新文件系统签名(判定行的
// 事实面提升——域确认谓词消费的事实)。CollectedAt 严格晚于退休水位线
// (stub 的 invalidate 以现取时刻为水位线)。Mounts 携带挂载证据(身份
// 决策表的 LOCATION 轴:销毁预检按绑定路径核对挂载点),与挂载表替身的
// mounted 位一致。
func (s *stubHostManager) postScan(fsUUID string) *storage.CommittedScan {
	now := time.Now().UTC().Add(time.Minute)
	scan := &storage.CommittedScan{
		ScanID: "scan-post", BootID: "boot-test", Coverage: storage.DeviceCoverageComplete,
		Producer: storage.DeviceScanProducer, StartedAt: now.Add(-time.Second), CollectedAt: now,
		CommittedAt: now,
		Judged: []storage.JudgedDevice{{
			Device:    storage.ObservedDevice{MajorMinor: "8:16", Name: "sdb", DeviceType: "disk", SizeBytes: 8_000_000_000, Fstype: "ext4", UUID: fsUUID},
			Judgement: storage.DeviceInUse,
		}},
		Devices: []storage.ObservedDevice{
			{MajorMinor: "8:16", Name: "sdb", DeviceType: "disk", SizeBytes: 8_000_000_000, Fstype: "ext4", UUID: fsUUID},
		},
	}
	if s.mounted {
		scan.Mounts = []storage.ObservedDeviceMount{{Device: "8:16", MountPoint: "/srv/spaces/tank", Fstype: "ext4"}}
	}
	return scan
}

// wipedScan 是擦除效应后的世界:同一盘签名缺席(空白),CollectedAt 每
// 次现取(严格晚于退休水位线——写后必观察的水位线兜底由此成立)。
func (s *stubHostManager) wipedScan() *storage.CommittedScan {
	now := time.Now().UTC().Add(time.Minute)
	return &storage.CommittedScan{
		ScanID: "scan-wiped", BootID: "boot-test", Coverage: storage.DeviceCoverageComplete,
		Producer: storage.DeviceScanProducer, StartedAt: now.Add(-time.Second), CollectedAt: now,
		CommittedAt: now,
		Judged: []storage.JudgedDevice{{
			Device:    storage.ObservedDevice{MajorMinor: "8:16", Name: "sdb", DeviceType: "disk", SizeBytes: 8_000_000_000},
			Judgement: storage.DeviceEligible,
		}},
		Devices: []storage.ObservedDevice{
			{MajorMinor: "8:16", Name: "sdb", DeviceType: "disk", SizeBytes: 8_000_000_000},
		},
	}
}

// mountinfoLine 是 mount.add 之后的挂载表行(mountinfo 词形:字段 3 =
// major:minor,字段 5 = 挂载点,分隔符 "-" 后第一个字段是 fstype)。
func mountinfoLine() string {
	return "22 1 8:16 / /srv/spaces/tank rw shared:1 - ext4 /dev/sdb1 rw\n"
}

func (s *stubHostManager) handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/service/storage-host/scan":
			var scan *storage.CommittedScan
			switch {
			case s.wipedWorld:
				scan = s.wipedScan()
			case s.stage == 0:
				scan = s.preScan()
			default:
				scan = s.postScan("fs-new-1")
			}
			writeTestJSON(w, http.StatusOK, map[string]any{"scan": scan, "fresh": true})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/service/storage-host/scan/invalidate":
			if !s.invalidateOK {
				writeTestJSON(w, http.StatusServiceUnavailable,
					map[string]any{"error": map[string]string{"code": "SERVER_BUSY", "message": "stub: invalidate down"}})
				return
			}
			if !s.wipedWorld {
				s.stage = 1 // 世界已变更:后续观察携带效应后签名
			}
			writeTestJSON(w, http.StatusOK, map[string]time.Time{"watermark": time.Now().UTC()})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/service/storage-host/resolve-ref":
			var body struct {
				Ref string `json:"ref"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			if strings.HasPrefix(body.Ref, "/dev/disk/by-partlabel/naslo-") {
				writeTestJSON(w, http.StatusOK, map[string]any{"resolved": true, "majorMinor": s.partitionMajorMinor})
				return
			}
			if body.Ref == "/dev/disk/by-id/ata-fake-8_16" {
				writeTestJSON(w, http.StatusOK, map[string]any{"resolved": true, "majorMinor": "8:16"})
				return
			}
			writeTestJSON(w, http.StatusOK, map[string]any{"resolved": false, "notExist": true, "detail": "stat: no such file"})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/service/storage-host/nested-mounts":
			writeTestJSON(w, http.StatusOK, map[string]any{"nested": []string{}})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/service/storage-host/effects/format":
			s.formatCalls++
			s.effectLog = append(s.effectLog, "format")
			writeTestJSON(w, http.StatusOK, map[string]any{"deviceRef": "/dev/disk/by-id/ata-fake-8_16", "fsType": "ext4", "fsUuid": "fs-new-1"})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/service/storage-host/effects/partition/mklabel":
			s.effectLog = append(s.effectLog, "mklabel")
			writeTestJSON(w, http.StatusOK, map[string]any{"deviceRef": "/dev/disk/by-id/ata-fake-8_16", "label": "gpt"})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/service/storage-host/effects/partition/mkpart":
			s.effectLog = append(s.effectLog, "mkpart")
			writeTestJSON(w, http.StatusOK, map[string]any{
				"deviceRef": "/dev/disk/by-id/ata-fake-8_16", "nodePath": s.partitionNode,
				"number": 1, "label": "gpt", "majorMinor": s.partitionMajorMinor, "sizeBytes": 7_999_000_000,
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/service/storage-host/effects/partition/format":
			s.effectLog = append(s.effectLog, "partition-format")
			writeTestJSON(w, http.StatusOK, map[string]any{"deviceRef": s.partitionNode, "fsType": "ext4", "fsUuid": "fs-new-1"})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/service/storage-host/effects/wipe":
			// 擦除效应腿(naslo-zq3u 销毁链竖切):证据前置镜像生产适配——
			// 无闸核验证据(major:minor/容量/期望 fs uuid)的呼叫在腿内拒绝;
			// 效应落地翻转世界(签名缺席),收据按 /dev/block/<major:minor>
			// 词形携带签名缺席确认。
			var req storage.DestroyRequest
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				s.t.Fatalf("decode wipe payload: %v", err)
			}
			s.wipeCalls++
			s.wipePayload = append(s.wipePayload, map[string]any{
				"majorMinor": req.MajorMinor, "serial": req.Serial,
				"sizeBytes": req.SizeBytes, "fsUuid": req.FSUUID,
			})
			s.effectLog = append(s.effectLog, "wipe")
			if req.MajorMinor != "8:16" || req.SizeBytes <= 0 || req.FSUUID != "fs-new-1" {
				s.t.Fatalf("wipe payload lacks the gate-verified evidence: %+v", req)
			}
			s.wipedWorld = true // 效应落地:世界是签名缺席的空白盘
			writeTestJSON(w, http.StatusOK, map[string]any{"deviceRef": "/dev/block/8:16", "cleared": true})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/service/storage-host/mount/call":
			var body struct {
				Action  string          `json:"action"`
				Payload json.RawMessage `json:"payload"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			s.effectLog = append(s.effectLog, "mount:"+body.Action)
			switch body.Action {
			case "mount.add":
				s.mounted = true
				writeTestJSON(w, http.StatusOK, map[string]any{"result": map[string]string{}})
			case "mountpoint.ensure":
				// 挂载点 ensure 腿(naslo-bt4m):收据按生产 helper 词形合成
				// (锚定读回的事实——目标/属主/位形),payload 留给钉测断言。
				var p map[string]any
				if err := json.Unmarshal(body.Payload, &p); err != nil {
					s.t.Fatalf("decode ensure payload: %v", err)
				}
				s.ensurePayloads = append(s.ensurePayloads, p)
				writeTestJSON(w, http.StatusOK, map[string]any{"result": map[string]any{
					"target": p["target"], "uid": p["uid"], "gid": p["gid"],
					"mode": 0o755, "created": true,
				}})
			case "fstab.add":
				writeTestJSON(w, http.StatusOK, map[string]any{"result": map[string]string{"backupPath": "/var/backups/fstab.bak"}})
			case "mount.remove":
				// 卸载腿(销毁链 detach):效应落地翻转挂载表世界——写后
				// 必观察的重探针据此看到证据缺席。
				s.mounted = false
				writeTestJSON(w, http.StatusOK, map[string]any{"result": map[string]string{}})
			case "fstab.remove":
				writeTestJSON(w, http.StatusOK, map[string]any{"result": map[string]string{}})
			default:
				s.t.Fatalf("unexpected mount action %q", body.Action)
			}
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/service/storage-host/mount/table":
			table := ""
			if s.mounted {
				table = mountinfoLine()
			}
			writeTestJSON(w, http.StatusOK, map[string]string{"table": table})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/service/storage-host/fstab":
			writeTestJSON(w, http.StatusOK, map[string]any{"ok": true, "fstab": "# test fstab\n"})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/service/storage-host/stat":
			var body struct {
				Path   string `json:"path"`
				Follow bool   `json:"follow"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			mode := fakeStatBlockDevice
			if body.Follow {
				mode = fakeStatDir
			}
			writeTestJSON(w, http.StatusOK, map[string]any{"ok": true, "mode": mode, "size": int64(0), "rdev": rdevMajorMinor(8, 16), "isDir": body.Follow})
		default:
			s.t.Fatalf("unexpected host leg call %s %s", r.Method, r.URL.Path)
		}
	})
}

// fakeStatBlockDevice/fakeStatDir 是替身 stat 腿的位形(块设备/目录;
// os.FileMode 的位形按 uint32 过线,Core 侧 wireFileInfo 按位重建)。
var (
	fakeStatBlockDevice = uint32(os.ModeDevice) | 0o660
	fakeStatDir         = uint32(os.ModeDir) | 0o755
)

// rdevMajorMinor 以 huge dev_t 编码渲染 st_rdev(与内核 new_encode_dev 同
// 规:minor 低 8 位 + major<<8 + minor 高位<<12)。
func rdevMajorMinor(major, minor uint64) uint64 {
	return (minor & 0xff) | (major << 8) | ((minor >> 8) << 12)
}

// writeTestJSON 是替身的应答渲染(tiny JSON,复用 canonical 编码词形)。
func writeTestJSON(w http.ResponseWriter, status int, v any) {
	data, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(data)
}

// TestChainCreateDiskVerticalEndToEnd 钉全链竖切:链动词 200 → 台账三行
// (space Managed/binding/mount APPLIED)只落 Core 库,效应依序到达宿主腿,
// 应答是重读台账行的 api 视图。
func TestChainCreateDiskVerticalEndToEnd(t *testing.T) {
	stub := newStubHostManager(t)
	host := httptest.NewServer(stub.handler())
	defer host.Close()
	asm := assembleCoreWithManager(t, host.URL)
	h := asm.Handler

	rec := doService(t, h, http.MethodPost, "/api/v1/service/storage/chains/create-disk",
		`{"actor":"usr-admin123","request":{"name":"tank","deviceMajorMinor":"8:16","deviceRef":"/dev/disk/by-id/ata-fake-8_16","mountPoint":"/srv/spaces/tank","fsType":"ext4"}}`,
		serviceToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("create-disk chain: status %d body %s", rec.Code, rec.Body.String())
	}
	var view struct {
		SpaceUID   string `json:"spaceUid"`
		Name       string `json:"name"`
		Management string `json:"management"`
		FsUUID     string `json:"fsUuid"`
		MountState string `json:"mountState"`
		FstabPath  string `json:"fstabBackupPath"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &view); err != nil {
		t.Fatalf("decode outcome: %v", err)
	}
	if view.SpaceUID == "" || view.Management != "Managed" || view.FsUUID != "fs-new-1" ||
		view.MountState != "APPLIED" || view.FstabPath != "/var/backups/fstab.bak" {
		t.Fatalf("outcome = %+v", view)
	}

	// 效应依序恰好一次:先格式化,再挂载点 ensure(目录半边)、mount.add、
	// 挂载证据确认后的 ensure(属主半边)、fstab.add(域链序,naslo-bt4m)。
	stub.mu.Lock()
	log := append([]string(nil), stub.effectLog...)
	ensures := append([]map[string]any(nil), stub.ensurePayloads...)
	calls := stub.formatCalls
	stub.mu.Unlock()
	want := []string{"format", "mount:mountpoint.ensure", "mount:mount.add", "mount:mountpoint.ensure", "mount:fstab.add"}
	if calls != 1 || len(log) != len(want) {
		t.Fatalf("effect log = %v (formatCalls %d), want %v", log, calls, want)
	}
	for i := range want {
		if log[i] != want[i] {
			t.Fatalf("effect log = %v, want %v", log, want)
		}
	}
	// ensure payload 携带记录挂载点与 Core 运行身份的数字 id 对(服务
	// 用户属主的装配注入,helper 按它 chown)。
	uid, gid := os.Getuid(), os.Getgid()
	if len(ensures) != 2 {
		t.Fatalf("ensure calls = %d, want 2 (directory + ownership halves)", len(ensures))
	}
	for i, p := range ensures {
		if p["target"] != "/srv/spaces/tank" || p["uid"] != float64(uid) || p["gid"] != float64(gid) {
			t.Fatalf("ensure payload #%d = %v, want the recorded mountpoint with the core process uid/gid (%d:%d)", i, p, uid, gid)
		}
	}

	// 台账行只落 Core 库,状态与审计主体如实。
	assertChainLedgerRows(t, asm, view.SpaceUID, "Managed", "APPLIED", "usr-admin123", "single_disk")
}

// TestChainDiskInitVerticalEndToEnd 钉初始化链竖切:分区表→分区文件系统
// 效应依序恰好一次,登记腿落台账三行,稳定引用解析到分区收据的内核身份。
func TestChainDiskInitVerticalEndToEnd(t *testing.T) {
	stub := newStubHostManager(t)
	host := httptest.NewServer(stub.handler())
	defer host.Close()
	asm := assembleCoreWithManager(t, host.URL)
	h := asm.Handler

	rec := doService(t, h, http.MethodPost, "/api/v1/service/storage/chains/disk-init",
		`{"actor":"usr-admin123","request":{"name":"vault","deviceMajorMinor":"8:16","deviceRef":"/dev/disk/by-id/ata-fake-8_16","table":"GPT","fsType":"ext4","registerSpace":true,"mountPoint":"/srv/spaces/tank","confirm":true}}`,
		serviceToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("disk-init chain: status %d body %s", rec.Code, rec.Body.String())
	}
	var view struct {
		DeviceMajorMinor string `json:"deviceMajorMinor"`
		Table            string `json:"table"`
		Partition        struct {
			NodePath   string `json:"nodePath"`
			MajorMinor string `json:"majorMinor"`
		} `json:"partition"`
		FSUUID          string `json:"fsUuid"`
		StableDeviceRef string `json:"stableDeviceRef"`
		Space           *struct {
			SpaceUID string `json:"spaceUid"`
		} `json:"space"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &view); err != nil {
		t.Fatalf("decode outcome: %v", err)
	}
	if view.DeviceMajorMinor != "8:16" || view.Table != "GPT" || view.Partition.MajorMinor != "8:17" ||
		view.FSUUID != "fs-new-1" || view.Space == nil || !strings.HasPrefix(view.StableDeviceRef, "/dev/disk/by-partlabel/naslo-") {
		t.Fatalf("outcome = %+v", view)
	}

	// 效应依序恰好一次:建表 → 建分区 → 分区文件系统 → 挂载点 ensure
	// (目录半边)→ mount.add → 挂载证据确认后的 ensure(属主半边)→ fstab。
	stub.mu.Lock()
	log := append([]string(nil), stub.effectLog...)
	stub.mu.Unlock()
	want := []string{"mklabel", "mkpart", "partition-format",
		"mount:mountpoint.ensure", "mount:mount.add", "mount:mountpoint.ensure", "mount:fstab.add"}
	if len(log) != len(want) {
		t.Fatalf("effect log = %v, want %v", log, want)
	}
	for i := range want {
		if log[i] != want[i] {
			t.Fatalf("effect log = %v, want %v", log, want)
		}
	}

	assertChainLedgerRows(t, asm, view.Space.SpaceUID, "Managed", "APPLIED", "usr-admin123", "disk_init")
}

// assertChainLedgerRows 是台账落行的验收半边:空间行(管理类别)、挂载行
// (状态)与创建审计行(主体/链词)恰好存在——写后必观察的测试面。
func assertChainLedgerRows(t *testing.T, asm *Assembly, spaceUID, management, mountState, actor, chain string) {
	t.Helper()
	ctx := context.Background()
	var count int
	if err := asm.db.Read(ctx, func(q sqlite.Querier) error {
		return q.QueryRowContext(ctx,
			"SELECT COUNT(*) FROM storage_spaces WHERE id = ? AND management = ?", spaceUID, management).Scan(&count)
	}); err != nil || count != 1 {
		t.Fatalf("space row: count %d err %v", count, err)
	}
	if err := asm.db.Read(ctx, func(q sqlite.Querier) error {
		return q.QueryRowContext(ctx,
			"SELECT COUNT(*) FROM space_bindings WHERE space_id = ? AND fs_uuid = 'fs-new-1'", spaceUID).Scan(&count)
	}); err != nil || count != 1 {
		t.Fatalf("binding row: count %d err %v", count, err)
	}
	if err := asm.db.Read(ctx, func(q sqlite.Querier) error {
		return q.QueryRowContext(ctx,
			"SELECT COUNT(*) FROM mount_records WHERE space_id = ? AND state = ?", spaceUID, mountState).Scan(&count)
	}); err != nil || count != 1 {
		t.Fatalf("mount row: count %d err %v", count, err)
	}
	if err := asm.db.Read(ctx, func(q sqlite.Querier) error {
		return q.QueryRowContext(ctx,
			"SELECT COUNT(*) FROM audit_events WHERE source = 'API' AND actor_id = ? AND action = 'storage.create' AND details_json LIKE ?",
			actor, "%"+chain+"%").Scan(&count)
	}); err != nil || count != 1 {
		t.Fatalf("audit row: count %d err %v (the creation audit must carry the actor and the chain word)", count, err)
	}
}

// TestChainGateRefusalZeroLedger 钉四拒腿闸:带签名的目标 typed 拒绝,
// 格式化效应零呼叫、台账零行(拒绝即零效应零写)。
func TestChainGateRefusalZeroLedger(t *testing.T) {
	stub := newStubHostManager(t)
	// 效应前世界就带签名(observe 携带 fstype):空白盘闸的
	// SIGNATURE_PRESENT 拒绝在一切效应之前。
	stub.mu.Lock()
	stub.stage = 1 // 让 stub 直接回答 postScan(带签名、CollectedAt 新鲜)
	stub.mu.Unlock()
	host := httptest.NewServer(stub.handler())
	defer host.Close()
	asm := assembleCoreWithManager(t, host.URL)
	h := asm.Handler

	rec := doService(t, h, http.MethodPost, "/api/v1/service/storage/chains/create-disk",
		`{"actor":"usr-admin123","request":{"name":"tank","deviceMajorMinor":"8:16","deviceRef":"/dev/disk/by-id/ata-fake-8_16","mountPoint":"/srv/spaces/tank","fsType":"ext4"}}`,
		serviceToken)
	if rec.Code == http.StatusOK || rec.Code == http.StatusInternalServerError {
		t.Fatalf("signed target must be refused by the blank-disk gate: status %d body %s", rec.Code, rec.Body.String())
	}
	stub.mu.Lock()
	calls := stub.formatCalls
	stub.mu.Unlock()
	if calls != 0 {
		t.Fatalf("format effect called %d times; the gate refusal must precede any effect", calls)
	}
	assertZeroLedgerRows(t, asm)
}

// TestChainEffectUncertainZeroLedger 钉效应 UNCERTAIN:格式化腿答结果不
// 明(helper 决策已发、效应可能已落)→ 链 typed OPERATION_UNCERTAIN 上抛、
// 零台账(结算不认无自证的效应)。
func TestChainEffectUncertainZeroLedger(t *testing.T) {
	stub := newStubHostManager(t)
	host := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/service/storage-host/effects/format" {
			writeTestJSON(w, http.StatusServiceUnavailable, map[string]any{
				"error": map[string]string{"code": "OPERATION_UNCERTAIN", "message": "the mkfs answer was lost; the effect may have landed"}})
			return
		}
		stub.handler().ServeHTTP(w, r)
	}))
	defer host.Close()
	asm := assembleCoreWithManager(t, host.URL)
	h := asm.Handler

	rec := doService(t, h, http.MethodPost, "/api/v1/service/storage/chains/create-disk",
		`{"actor":"usr-admin123","request":{"name":"tank","deviceMajorMinor":"8:16","deviceRef":"/dev/disk/by-id/ata-fake-8_16","mountPoint":"/srv/spaces/tank","fsType":"ext4"}}`,
		serviceToken)
	requireServiceCode(t, rec, http.StatusServiceUnavailable, errs.CodeOperationUncertain)
	assertZeroLedgerRows(t, asm)
}

// TestChainInvalidatePoisonRefusesObservation 钉退休语义的 UNCERTAIN 收口:
// invalidate 不可证实(有界重试耗尽)→ 后续观察拒绝(SERVER_BUSY),
// 链拒绝零台账——绝不在未证实退休的世界上继续效应链(「写后必观察」
// 可能拿到效应前扫描)。
func TestChainInvalidatePoisonRefusesObservation(t *testing.T) {
	stub := newStubHostManager(t)
	stub.mu.Lock()
	stub.invalidateOK = false
	stub.mu.Unlock()
	host := httptest.NewServer(stub.handler())
	defer host.Close()
	asm := assembleCoreWithManager(t, host.URL)
	h := asm.Handler

	rec := doService(t, h, http.MethodPost, "/api/v1/service/storage/chains/create-disk",
		`{"actor":"usr-admin123","request":{"name":"tank","deviceMajorMinor":"8:16","deviceRef":"/dev/disk/by-id/ata-fake-8_16","mountPoint":"/srv/spaces/tank","fsType":"ext4"}}`,
		serviceToken)
	requireServiceCode(t, rec, http.StatusServiceUnavailable, errs.CodeServerBusy)
	stub.mu.Lock()
	calls := stub.formatCalls
	stub.mu.Unlock()
	if calls != 1 {
		t.Fatalf("format effect called %d times, want exactly 1 (the chain refuses after the effect, at the unconfirmable post-effect observation)", calls)
	}
	assertZeroLedgerRows(t, asm)
}

// TestChainTopologyCoordinatedRead 钉拓扑协调读:行事实直读 Core 库
// (seed 两行绑定/未绑定),设备判定集经宿主腿扫描回取,域纯函数在 Core
// 侧闭合——关系与去重聚合如实呈现;扫描缺席 = 组如实 Unobserved。
func TestChainTopologyCoordinatedRead(t *testing.T) {
	stub := newStubHostManager(t)
	host := httptest.NewServer(stub.handler())
	defer host.Close()
	asm := assembleCoreWithManager(t, host.URL)
	h := asm.Handler

	// seed:一行 Managed 空间 + fs 绑定(与 stub 扫描的 fs-new-1 同组)。
	managed, err := storage.CreateSpace(context.Background(), asm.db, storage.SpaceSpec{Name: "tank"})
	if err != nil {
		t.Fatalf("seed space: %v", err)
	}
	if _, err := storage.AdoptSpace(context.Background(), asm.db, managed.UID, managed.EntityVersion,
		storage.BindingSpec{Provider: storage.ProviderSingleDisk, FsUUID: "fs-new-1", Path: "/srv/spaces/tank"}); err != nil {
		t.Fatalf("seed binding: %v", err)
	}
	if _, err := storage.CreateSpace(context.Background(), asm.db, storage.SpaceSpec{Name: "loose"}); err != nil {
		t.Fatalf("seed external: %v", err)
	}

	// 拓扑的设备判定集取当前扫描世界:置阶段 1(判定行携带 fs-new-1 的
	// 签名——组被观察,容量取代表设备)。
	stub.mu.Lock()
	stub.stage = 1
	stub.mu.Unlock()

	rec := doService(t, h, http.MethodGet, "/api/v1/service/storage/topology", "", serviceToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("topology: status %d body %s", rec.Code, rec.Body.String())
	}
	var doc struct {
		Spaces []struct {
			SpaceUID  string `json:"spaceUid"`
			Relations []struct {
				OtherSpaceUID string `json:"otherSpaceUid"`
				Kind          string `json:"kind"`
			} `json:"relations"`
		} `json:"spaces"`
		Aggregate struct {
			BackendFSCount int              `json:"backendFsCount"`
			Groups         []map[string]any `json:"groups"`
			TotalBytes     int64            `json:"totalBytes"`
			UnboundSpaces  int              `json:"unboundSpaces"`
		} `json:"aggregate"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &doc); err != nil {
		t.Fatalf("decode topology: %v", err)
	}
	if len(doc.Spaces) != 2 {
		t.Fatalf("topology spaces = %+v, want two entries", doc.Spaces)
	}
	// Managed 空间的组被扫描判定集观察(fs-new-1 在 postScan 的判定行上):
	// 容量入账一次;External 空间如实 Unbound。
	if doc.Aggregate.BackendFSCount != 1 || doc.Aggregate.TotalBytes != 8_000_000_000 ||
		doc.Aggregate.UnboundSpaces != 1 || len(doc.Aggregate.Groups) != 1 {
		t.Fatalf("aggregate = %+v, want one observed fs group at the scanned capacity and one unbound space", doc.Aggregate)
	}
}

// TestChainMalformedBodyTypedRefusal 钉形状门:畸形链请求体 typed
// SCHEMA_INVALID,零效应零台账。
func TestChainMalformedBodyTypedRefusal(t *testing.T) {
	stub := newStubHostManager(t)
	host := httptest.NewServer(stub.handler())
	defer host.Close()
	asm := assembleCoreWithManager(t, host.URL)
	h := asm.Handler

	rec := doService(t, h, http.MethodPost, "/api/v1/service/storage/chains/create-disk",
		`{"actor":"usr-admin123","request":{"name":"tank","unknown_field":1}}`, serviceToken)
	requireServiceCode(t, rec, http.StatusUnprocessableEntity, errs.CodeSchemaInvalid)
	assertZeroLedgerRows(t, asm)
}

// assertZeroLedgerRows 钉「拒绝即零写」:三张台账表恒零行。
func assertZeroLedgerRows(t *testing.T, asm *Assembly) {
	t.Helper()
	for _, table := range []string{"storage_spaces", "space_bindings", "mount_records"} {
		var count int
		if err := asm.db.Read(context.Background(), func(q sqlite.Querier) error {
			return q.QueryRowContext(context.Background(), "SELECT COUNT(*) FROM "+table).Scan(&count)
		}); err != nil {
			t.Fatalf("count %s: %v", table, err)
		}
		if count != 0 {
			t.Fatalf("%s carries %d rows; a refused chain must leave the ledger empty", table, count)
		}
	}
}
